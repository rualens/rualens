package branding

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestNormalizeColor(t *testing.T) {
	for in, want := range map[string]string{" #1D4ED8 ": "#1d4ed8", "#000000": "#000000"} {
		if got, err := NormalizeColor(in); err != nil || got != want {
			t.Errorf("NormalizeColor(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "1d4ed8", "#fff", "#1d4ed8ff", "red", "#gggggg"} {
		if _, err := NormalizeColor(bad); err == nil {
			t.Errorf("NormalizeColor(%q) accepted", bad)
		}
	}
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.Black)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCheckLogo(t *testing.T) {
	p := pngBytes(t)
	if got, err := CheckLogo(TypePNG, p); err != nil || !bytes.Equal(got, p) {
		t.Errorf("PNG: %v", err)
	}
	// The declared type must match the content.
	if _, err := CheckLogo(TypeJPEG, p); err == nil {
		t.Error("PNG accepted as JPEG")
	}
	if _, err := CheckLogo(TypePNG, []byte("not an image")); err == nil {
		t.Error("garbage accepted as PNG")
	}
	if _, err := CheckLogo("image/gif", p); err == nil {
		t.Error("GIF accepted")
	}
	if _, err := CheckLogo(TypePNG, nil); err == nil {
		t.Error("empty logo accepted")
	}
	big := append(p, make([]byte, MaxLogoBytes)...)
	if _, err := CheckLogo(TypePNG, big); !errors.Is(err, ErrTooLarge) {
		t.Errorf("large logo: %v", err)
	}
}

func TestSanitizeSVG(t *testing.T) {
	in := `<?xml version="1.0"?>
<!-- made by hand -->
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"
     xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" viewBox="0 0 10 10" onload="alert(1)" inkscape:version="1">
  <script>alert(1)</script>
  <style>@import url(https://evil.example/x.css);</style>
  <defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/></linearGradient></defs>
  <rect width="10" height="10" fill="url(#g)" onclick="x()"/>
  <rect width="5" height="5" fill="url( 'https://evil.example/p' )"/>
  <circle r="2" style="fill: red"/>
  <circle r="3" style="background: url(https://evil.example/t)"/>
  <use xlink:href="#g"/>
  <use href="https://evil.example/sprite.svg#a"/>
  <a href="javascript:alert(1)"><path d="M0 0"/></a>
  <foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject>
  <image href="https://evil.example/i.png"/>
  <inkscape:thing><rect/></inkscape:thing>
  <text font-size="2">A &amp; B</text>
</svg>`
	got, err := SanitizeSVG([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, bad := range []string{"script", "alert", "onload", "onclick", "style>", "@import", "evil.example", "foreignObject",
		"<image", "<a", "inkscape", "xlink", "<!--", "<?xml", "background"} {
		if strings.Contains(s, bad) {
			t.Errorf("sanitized SVG contains %q:\n%s", bad, s)
		}
	}
	for _, good := range []string{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">`, `fill="url(#g)"`,
		`<stop offset="0" stop-color="#fff"></stop>`, `style="fill: red"`, `<use href="#g"></use>`, `A &amp; B`} {
		if !strings.Contains(s, good) {
			t.Errorf("sanitized SVG lacks %q:\n%s", good, s)
		}
	}

	for name, bad := range map[string]string{
		"not svg":   `<html><svg/></html>`,
		"doctype":   `<!DOCTYPE svg [<!ENTITY x "y">]><svg xmlns="http://www.w3.org/2000/svg">&x;</svg>`,
		"malformed": `<svg xmlns="http://www.w3.org/2000/svg"><g></svg>`,
		"empty":     ``,
	} {
		if _, err := SanitizeSVG([]byte(bad)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := CheckLogo(TypeSVG, []byte(in)); err != nil {
		t.Errorf("CheckLogo SVG: %v", err)
	}
}
