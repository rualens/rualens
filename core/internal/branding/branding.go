// Package branding validates the logo and brand colour an organization sets
// to personalize the app for its members.
package branding

import (
	"bytes"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for DecodeConfig
	_ "image/png"  // registers the PNG decoder for DecodeConfig
	"regexp"
	"strings"

	"github.com/rualens/rualens/core/internal/apimsg"
)

// MaxLogoBytes bounds the size of a logo.
const MaxLogoBytes = 512 << 10

// Logo types accepted.
const (
	TypePNG  = "image/png"
	TypeJPEG = "image/jpeg"
	TypeSVG  = "image/svg+xml"
)

var colorRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// NormalizeColor returns a brand colour as lowercase #rrggbb, or an error.
func NormalizeColor(c string) (string, error) {
	c = strings.ToLower(strings.TrimSpace(c))
	if !colorRe.MatchString(c) {
		return "", apimsg.New("brand_color_invalid", "brand_color must be a colour such as #1d4ed8")
	}
	return c, nil
}

// ErrTooLarge is returned for a logo over MaxLogoBytes.
var ErrTooLarge = apimsg.New("logo_too_large", "the logo must be at most {kb} KB", "kb", MaxLogoBytes>>10)

// CheckLogo validates a logo of the given media type and returns the bytes to
// store: raster images as they are once they decode, SVG sanitized.
func CheckLogo(contentType string, data []byte) ([]byte, error) {
	if len(data) > MaxLogoBytes {
		return nil, ErrTooLarge
	}
	if len(data) == 0 {
		return nil, apimsg.New("logo_empty", "the logo is empty")
	}
	switch contentType {
	case TypePNG, TypeJPEG:
		_, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || "image/"+format != contentType {
			return nil, apimsg.New("logo_invalid_image", "the logo is not a valid {format} image", "format", strings.ToUpper(strings.TrimPrefix(contentType, "image/")))
		}
		return data, nil
	case TypeSVG:
		return SanitizeSVG(data)
	}
	return nil, apimsg.New("logo_type", "the logo must be a PNG, JPEG or SVG image")
}
