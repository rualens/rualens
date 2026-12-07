package zitadel

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
)

// symbol is the RuaLens symbol of docs/brand as a PNG, which email clients
// show where they would not show an SVG.
//
//go:embed brand/symbol.png
var symbol []byte

// labelPolicy holds the colours of ui/src/index.css, light and dark, and
// hides the "Powered by ZITADEL" watermark.
var labelPolicy = map[string]any{
	"primaryColor":        "#111110",
	"backgroundColor":     "#ececea",
	"warnColor":           "#e0453f",
	"fontColor":           "#111110",
	"primaryColorDark":    "#f1f1ee",
	"backgroundColorDark": "#0d0d0c",
	"warnColorDark":       "#ef5e57",
	"fontColorDark":       "#f1f1ee",
	"disableWatermark":    true,
	"hideLoginNameSuffix": false,
	"themeMode":           "THEME_MODE_AUTO",
}

// brandingAssets are uploaded as the logo and icon, for light and dark.
var brandingAssets = []string{"logo", "logo/dark", "icon", "icon/dark"}

// BrandingVersion identifies the branding ensureBranding applies, so a run
// with the same branding changes nothing.
func BrandingVersion() string {
	h := sha256.New()
	b, _ := json.Marshal(labelPolicy)
	h.Write(b)
	h.Write(symbol)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ensureBranding gives Zitadel's emails and console the RuaLens colours and
// symbol, without the watermark, unless the branding of version applied
// is already the current one.
func (c *client) ensureBranding(ctx context.Context, applied string) (string, error) {
	version := BrandingVersion()
	if applied == version {
		return version, nil
	}
	err := c.do(ctx, http.MethodPut, "/admin/v1/policies/label", labelPolicy, nil)
	if err != nil && !isNoChanges(err) {
		return "", fmt.Errorf("zitadel: update the label policy: %w", err)
	}
	for _, a := range brandingAssets {
		if err := c.upload(ctx, "/assets/v1/instance/policy/label/"+a, "rualens.png", "image/png", symbol); err != nil {
			return "", fmt.Errorf("zitadel: upload the %s: %w", a, err)
		}
	}
	if err := c.do(ctx, http.MethodPost, "/admin/v1/policies/label/_activate", map[string]any{}, nil); err != nil {
		return "", fmt.Errorf("zitadel: activate the label policy: %w", err)
	}
	slog.Info("applied the RuaLens branding to Zitadel", "version", version)
	return version, nil
}

// upload sends a file to an asset endpoint as multipart form data.
func (c *client) upload(ctx context.Context, path, name, contentType string, data []byte) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("zitadel: POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return &apiError{Status: resp.StatusCode, Body: string(b), Path: path}
	}
	return nil
}
