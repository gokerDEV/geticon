<a href="https://goker.dev">
  <img align="right" src="https://raw.githubusercontent.com/gokerDEV/geticon/master/assets/logo-animation.svg" width="44" alt="goker" />
</a>

[![License: MIT](https://img.shields.io/badge/license-MIT-111113.svg)](./LICENSE)
[![Zero Dependencies](https://img.shields.io/badge/dependencies-0-111113.svg)](#)
[![Go 1.23+](https://img.shields.io/badge/Go-1.23+-111113.svg)](#)
[![PHP 8.2+](https://img.shields.io/badge/PHP-8.2+-111113.svg)](#)
[![Series: The Return of the Living Dead](https://img.shields.io/badge/series-living%20dead-111113.svg)](https://goker.me/the-return-of-the-living-dead)

# geticon

Zero-dependency website favicon & app-icon extractor — resurrected from 2012's `geticon.org` PHP 5 / ImageMagick service as a **single static Go binary (library + CLI + self-hostable HTTP microservice + Docker)** plus a modern **PHP 8.2+ single-file class**.

No hosted SaaS bottleneck, no `exec('convert ...')` shell calls, no external packages.

---

## Why Resurrect Without a Hosted Service?

In 2012 we hosted `geticon.org` publicly, which meant paying for bandwidth, caching abuse, and running ImageMagick over untrusted `.ico` uploads. In 2026 you just embed the library or run your own tiny static binary (~7 MB Docker image):

- **Smart discovery:** Parses `<link rel="icon">`, `<link rel="apple-touch-icon">`, `<link rel="manifest">` (`site.webmanifest` icons), and `/favicon.{svg,png,ico}` — ranked by format & resolution.
- **Built-in pure-Go ICO → PNG decoder:** Extracts PNG-wrapped and 24/32-bit DIB BMP `.ico` frames completely in memory (zero ImageMagick).
- **SSRF protection built in:** Blocks loopback, private RFC1918, CGNAT, and cloud metadata IPs (`169.254.169.254`, `127.0.0.1`, `::1`) by default.
- **Deterministic monogram fallback:** Returns a clean 64×64 SVG monogram instead of a broken image when a site has no icon.

---

## Quick Start (Go CLI & Self-Hosted Server)

```bash
go install github.com/gokerDEV/geticon/cmd/geticon@latest

# Download the highest-quality icon for a site (converts .ico -> .png in-memory)
geticon fetch github.com -o github.png

# Inspect all discovered icon candidates as JSON
geticon inspect goker.dev

# Run your own self-hosted favicon microservice (replaces geticon.org)
geticon serve --addr :8080
# -> GET http://localhost:8080/icon?url=github.com
# -> GET http://localhost:8080/inspect?url=github.com
```

### Go Library

```go
package main

import (
    "context"
    "os"

    "github.com/gokerDEV/geticon"
)

func main() {
    client := geticon.NewClient(geticon.Options{ConvertICO: true})
    icon, err := client.Fetch(context.Background(), "github.com")
    if err != nil {
        panic(err)
    }
    _ = os.WriteFile("github.png", icon.Data, 0o644)
}
```

### Docker (~7 MB Distroless Container)

```bash
docker build -t geticon .
docker run -p 8080:8080 geticon
```

### PHP 8.2+ Single-File Drop-In ([`php/GetIcon.php`](./php/GetIcon.php))

```php
<?php
require_once 'php/GetIcon.php';

$icon = (new \Goker\GetIcon\GetIcon())->fetch('github.com');
header('Content-Type: ' . $icon['content_type']);
echo $icon['data'];
```

---

## Legacy 2012 Archive

The original 2012 PHP 5 / ImageMagick `geticon.org` class (`v1.0.0`) is preserved intact in the [`legacy-2012`](https://github.com/gokerDEV/geticon/tree/legacy-2012) branch and [`v1.0.0-legacy`](https://github.com/gokerDEV/geticon/releases/tag/v1.0.0-legacy) git tag.

---

This is part of my ["The Return of the Living Dead"](https://goker.me/the-return-of-the-living-dead) project — returning 10+ year-old projects back to life with vibecoding (Gemini).

If you love free and open source software, [support me on GitHub](https://github.com/sponsors/gokerDEV).

---
<p>
  <a href="https://goker.dev">
    <img src="https://raw.githubusercontent.com/gokerDEV/geticon/master/assets/logo.svg" height="28" alt="goker" align="right" />
  </a>
</p>
