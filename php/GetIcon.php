<?php

declare(strict_types=1);

namespace Goker\GetIcon;

/**
 * Zero-dependency PHP 8.2+ website favicon extractor — modernized successor
 * to 2012's `class.geticon.php` (no ImageMagick `exec()`, SSRF-guarded).
 *
 * @license MIT
 * @author  goker <https://goker.dev>
 */
final class GetIcon
{
    private const USER_AGENT = 'geticon/2.0 (+https://github.com/gokerDEV/geticon)';

    public function __construct(
        private readonly int $timeoutSeconds = 6,
        private readonly bool $allowPrivateHosts = false,
    ) {}

    /**
     * Discovers and fetches the best available icon for a domain or URL.
     *
     * @return array{domain:string,source_url:string,content_type:string,data:string,is_fallback:bool}
     */
    public function fetch(string $target): array
    {
        $url = $this->normalizeUrl($target);
        $host = strtolower(preg_replace('/^www\./i', '', parse_url($url, PHP_URL_HOST) ?? '') ?? '');

        foreach ($this->discover($url) as $candidate) {
            $resp = $this->httpGet($candidate['url'], 2 * 1024 * 1024);
            if ($resp === null || $resp['body'] === '') {
                continue;
            }
            if (stripos($resp['content_type'], 'text/html') !== false) {
                continue;
            }
            return [
                'domain' => $host,
                'source_url' => $candidate['url'],
                'content_type' => $resp['content_type'] ?: 'image/x-icon',
                'data' => $resp['body'],
                'is_fallback' => false,
            ];
        }

        return [
            'domain' => $host,
            'source_url' => '',
            'content_type' => 'image/svg+xml',
            'data' => self::fallbackMonogramSvg($host),
            'is_fallback' => true,
        ];
    }

    /**
     * Discovers ranked icon candidate URLs from HTML <link> tags + fallbacks.
     *
     * @return list<array{url:string,rel:string,score:int}>
     */
    public function discover(string $target): array
    {
        $url = $this->normalizeUrl($target);
        $parts = parse_url($url);
        $origin = ($parts['scheme'] ?? 'https') . '://' . ($parts['host'] ?? '');
        $candidates = [];
        $seen = [];

        $html = $this->httpGet($url, 512 * 1024);
        if ($html !== null && preg_match_all('/<link\b[^>]*>/i', $html['body'], $tags)) {
            foreach ($tags[0] as $tag) {
                if (!preg_match('/\brel\s*=\s*["\']?([^"\'>]+)["\']?/i', $tag, $relM)) {
                    continue;
                }
                if (!preg_match('/\bhref\s*=\s*["\']?([^"\'\s>]+)["\']?/i', $tag, $hrefM)) {
                    continue;
                }
                $rel = strtolower(trim($relM[1]));
                if (!str_contains($rel, 'icon')) {
                    continue;
                }
                $abs = $this->resolveUrl($origin, trim($hrefM[1]));
                if ($abs === null || isset($seen[$abs])) {
                    continue;
                }
                $seen[$abs] = true;
                $score = str_ends_with(strtolower($abs), '.svg') ? 120
                    : (str_ends_with(strtolower($abs), '.png') ? 100 : 60);
                if (str_contains($rel, 'apple-touch-icon')) {
                    $score += 20;
                }
                $candidates[] = ['url' => $abs, 'rel' => $rel, 'score' => $score];
            }
        }

        foreach (['/favicon.svg' => 30, '/apple-touch-icon.png' => 25, '/favicon.ico' => 10] as $path => $score) {
            $abs = $origin . $path;
            if (!isset($seen[$abs])) {
                $candidates[] = ['url' => $abs, 'rel' => 'fallback', 'score' => $score];
            }
        }

        usort($candidates, static fn(array $a, array $b): int => $b['score'] <=> $a['score']);
        return $candidates;
    }

    public static function fallbackMonogramSvg(string $host): string
    {
        $letter = '?';
        if (preg_match('/[a-z0-9]/i', $host, $m)) {
            $letter = strtoupper($m[0]);
        }
        return '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64">'
            . '<rect width="64" height="64" rx="14" fill="#111113"/>'
            . '<text x="32" y="34" text-anchor="middle" dominant-baseline="central" fill="#f4f4f5" '
            . 'font-family="system-ui,sans-serif" font-size="30" font-weight="600">' . $letter . '</text></svg>';
    }

    private function normalizeUrl(string $raw): string
    {
        $trimmed = trim($raw);
        if (!str_contains($trimmed, '://')) {
            $trimmed = 'https://' . ltrim($trimmed, '/');
        }
        $parts = parse_url($trimmed);
        $scheme = strtolower($parts['scheme'] ?? '');
        if (!in_array($scheme, ['http', 'https'], true) || empty($parts['host'])) {
            throw new \InvalidArgumentException('Invalid target URL.');
        }
        return $trimmed;
    }

    private function resolveUrl(string $origin, string $href): ?string
    {
        if (str_starts_with($href, '//')) {
            return 'https:' . $href;
        }
        if (preg_match('/^https?:\/\//i', $href)) {
            return $href;
        }
        if (str_starts_with($href, '/')) {
            return $origin . $href;
        }
        return $origin . '/' . $href;
    }

    /** @return array{body:string,content_type:string}|null */
    private function httpGet(string $url, int $maxBytes): ?array
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (!$host) {
            return null;
        }
        if (!$this->allowPrivateHosts) {
            $ip = gethostbyname($host);
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE) === false) {
                return null;
            }
        }

        $ctx = stream_context_create([
            'http' => [
                'method' => 'GET',
                'timeout' => $this->timeoutSeconds,
                'header' => "User-Agent: " . self::USER_AGENT . "\r\n",
                'follow_location' => 1,
                'max_redirects' => 4,
            ],
        ]);
        $body = @file_get_contents($url, false, $ctx, 0, $maxBytes);
        if ($body === false) {
            return null;
        }
        $ct = '';
        foreach ($http_response_header ?? [] as $hdr) {
            if (stripos($hdr, 'Content-Type:') === 0) {
                $ct = trim(explode(';', substr($hdr, 13))[0]);
            }
        }
        return ['body' => $body, 'content_type' => $ct];
    }
}
