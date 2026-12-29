package geticon

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 17, G: 17, B: 19, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func makePNGWrappedICO(pngBytes []byte, w, h byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type = ICO
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // count = 1
	buf.Write([]byte{w, h, 0, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngBytes)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(22))
	buf.Write(pngBytes)
	return buf.Bytes()
}

func TestNormalizeTargetURL(t *testing.T) {
	u, err := NormalizeTargetURL("github.com")
	if err != nil || u.String() != "https://github.com/" {
		t.Fatalf("unexpected normalize result: %v, %v", u, err)
	}
	if _, err := NormalizeTargetURL("file:///etc/passwd"); err == nil {
		t.Fatal("expected file:// scheme to be rejected")
	}
}

func TestSSRFBlocking(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.0.0.5", "192.168.1.1", "169.254.169.254", "::1"}
	for _, s := range blocked {
		if !IsBlockedIP(net.ParseIP(s)) {
			t.Errorf("expected %s to be blocked", s)
		}
	}
	if IsBlockedIP(net.ParseIP("1.1.1.1")) {
		t.Error("expected public IP 1.1.1.1 to be allowed")
	}
}

func TestParseHTMLAndManifestIcons(t *testing.T) {
	base, _ := url.Parse("https://example.com/")
	html := `<!doctype html><html><head>
		<link rel="shortcut icon" href="/favicon.ico">
		<link rel="icon" type="image/svg+xml" href="/assets/icon.svg">
		<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png">
		<link rel="manifest" href="/site.webmanifest">
	</head></html>`

	icons, manifest := ParseHTMLIcons(base, html)
	if manifest != "https://example.com/site.webmanifest" {
		t.Fatalf("unexpected manifest URL: %q", manifest)
	}
	if len(icons) != 3 {
		t.Fatalf("expected 3 HTML icons, got %d", len(icons))
	}
	if !strings.HasSuffix(icons[0].URL, "apple-touch-icon.png") && !strings.HasSuffix(icons[0].URL, "icon.svg") {
		t.Fatalf("expected SVG or 180px apple-touch-icon ranked first, got %+v", icons[0])
	}

	mIcons := ParseManifestIcons(base, []byte(`{"icons":[{"src":"/icon-512.png","sizes":"512x512","type":"image/png"}]}`))
	if len(mIcons) != 1 || mIcons[0].Width != 512 {
		t.Fatalf("unexpected manifest icons: %+v", mIcons)
	}
}

func TestExtractPNGFromICO(t *testing.T) {
	rawPNG := makeTestPNG(32, 32)
	ico := makePNGWrappedICO(rawPNG, 32, 32)
	out, w, h, err := ExtractPNGFromICO(ico)
	if err != nil {
		t.Fatalf("ExtractPNGFromICO failed: %v", err)
	}
	if w != 32 || h != 32 || !bytes.Equal(out, rawPNG) {
		t.Fatalf("unexpected extracted PNG: %dx%d (%d bytes)", w, h, len(out))
	}
}

func TestFetchEndToEndAndFallback(t *testing.T) {
	pngIcon := makeTestPNG(64, 64)
	icoIcon := makePNGWrappedICO(pngIcon, 64, 64)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<link rel="icon" href="/favicon.ico">`))
		case "/favicon.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			_, _ = w.Write(icoIcon)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(Options{
		Timeout:      3 * time.Second,
		AllowPrivate: true,
		ConvertICO:   true,
	})

	res, err := client.Fetch(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if res.IsFallback || res.ContentType != "image/png" || !bytes.Equal(res.Data, pngIcon) {
		t.Fatalf("expected converted PNG from ICO, got fallback=%v ct=%s len=%d", res.IsFallback, res.ContentType, len(res.Data))
	}

	// Verify monogram fallback when server returns 404 everywhere
	emptySrv := httptest.NewServer(http.NotFoundHandler())
	defer emptySrv.Close()
	fb, err := client.Fetch(context.Background(), emptySrv.URL)
	if err != nil {
		t.Fatalf("Fallback fetch failed: %v", err)
	}
	if !fb.IsFallback || fb.ContentType != "image/svg+xml" || !strings.Contains(string(fb.Data), "<svg") {
		t.Fatalf("expected SVG monogram fallback, got %+v", fb)
	}
}
