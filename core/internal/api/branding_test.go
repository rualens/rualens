package api

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/branding"
	"github.com/rualens/rualens/core/internal/config"
)

func TestOrgBranding(t *testing.T) {
	pool := testDB(t)
	orgID, users := testOrg(t, pool)
	_, otherUsers := testOrg(t, pool)
	h := testServer(t, pool, &config.Config{})
	base := "/api/v1/orgs/" + orgID.String()
	admin, viewer := users["admin"], users["viewer"]

	// sendLogo uploads a logo with a media type.
	sendLogo := func(user uuid.UUID, method, contentType string, data []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, base+"/logo", bytes.NewReader(data))
		req.Header.Set("X-Test-User", user.String())
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}

	// Brand colour: admins only, validated, null resets it, the name stays.
	if code, _ := do(t, h, viewer, http.MethodPatch, base+"/", `{"brand_color":"#1d4ed8"}`); code != http.StatusForbidden {
		t.Errorf("viewer colour: %d, want 403", code)
	}
	for _, bad := range []string{`{"brand_color":"blue"}`, `{"brand_color":"#12345"}`, `{"brand_color":3}`, `{"name":""}`} {
		if code, _ := do(t, h, admin, http.MethodPatch, base+"/", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	code, out := do(t, h, admin, http.MethodPatch, base+"/", `{"brand_color":" #1D4ED8 "}`)
	if code != http.StatusOK || out["brand_color"] != "#1d4ed8" || out["name"] == "" || out["logo_url"] != nil {
		t.Fatalf("set colour: %d %v", code, out)
	}
	if code, out := do(t, h, admin, http.MethodPatch, base+"/", `{"name":"Renamed"}`); code != http.StatusOK ||
		out["brand_color"] != "#1d4ed8" || out["name"] != "Renamed" {
		t.Errorf("rename keeps colour: %d %v", code, out)
	}

	// Default period and week start: validated, set apart from the rest, returned by /me.
	for _, bad := range []string{`{"default_period":"14"}`, `{"week_start":"friday"}`} {
		if code, _ := do(t, h, admin, http.MethodPatch, base+"/", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if code, out := do(t, h, admin, http.MethodGet, base+"/", ``); code != http.StatusOK ||
		out["default_period"] != "30" || out["week_start"] != "monday" {
		t.Errorf("defaults: %d %v", code, out)
	}
	if code, out := do(t, h, admin, http.MethodPatch, base+"/", `{"default_period":"this-month","week_start":"sunday"}`); code != http.StatusOK ||
		out["default_period"] != "this-month" || out["week_start"] != "sunday" || out["brand_color"] != "#1d4ed8" {
		t.Errorf("set period and week start: %d %v", code, out)
	}
	var prefs struct {
		Orgs []struct {
			ID            uuid.UUID `json:"id"`
			DefaultPeriod string    `json:"default_period"`
			WeekStart     string    `json:"week_start"`
		} `json:"orgs"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, "/api/v1/me", ``, &prefs); code != http.StatusOK {
		t.Fatalf("me: %d %s", code, body)
	}
	for _, o := range prefs.Orgs {
		if o.ID == orgID && (o.DefaultPeriod != "this-month" || o.WeekStart != "sunday") {
			t.Errorf("me: %+v", o)
		}
	}

	// Logo: admins only, type and size checked.
	if rec := sendLogo(viewer, http.MethodPut, branding.TypePNG, img.Bytes()); rec.Code != http.StatusForbidden {
		t.Errorf("viewer logo: %d, want 403", rec.Code)
	}
	if rec := sendLogo(admin, http.MethodPut, "image/gif", img.Bytes()); rec.Code != http.StatusBadRequest {
		t.Errorf("gif: %d, want 400", rec.Code)
	}
	if rec := sendLogo(admin, http.MethodPut, branding.TypeJPEG, img.Bytes()); rec.Code != http.StatusBadRequest {
		t.Errorf("png sent as jpeg: %d, want 400", rec.Code)
	}
	if rec := sendLogo(admin, http.MethodPut, branding.TypePNG, make([]byte, branding.MaxLogoBytes+1)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("large logo: %d, want 413", rec.Code)
	}
	if code, _ := do(t, h, viewer, http.MethodGet, base+"/logo", ``); code != http.StatusNotFound {
		t.Errorf("no logo: %d, want 404", code)
	}

	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><script>alert(1)</script><rect width="4" height="4" onclick="x()"/></svg>`
	rec := sendLogo(admin, http.MethodPut, "image/svg+xml; charset=utf-8", []byte(svg))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"logo_url":"/api/v1/orgs/`+orgID.String()+`/logo?v=`) {
		t.Fatalf("svg logo: %d %s", rec.Code, rec.Body)
	}
	get := func(user uuid.UUID, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, base+"/logo", nil)
		req.Header.Set("X-Test-User", user.String())
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec = get(viewer, "")
	hd := rec.Header()
	if rec.Code != http.StatusOK || hd.Get("Content-Type") != branding.TypeSVG || hd.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(hd.Get("Content-Security-Policy"), "default-src 'none'") || !strings.HasPrefix(hd.Get("Cache-Control"), "private") ||
		hd.Get("ETag") == "" {
		t.Errorf("get logo: %d %v", rec.Code, hd)
	}
	if body := rec.Body.String(); strings.Contains(body, "script") || strings.Contains(body, "onclick") || !strings.Contains(body, "<rect") {
		t.Errorf("served svg = %s", body)
	}
	if rec := get(viewer, hd.Get("ETag")); rec.Code != http.StatusNotModified {
		t.Errorf("If-None-Match: %d, want 304", rec.Code)
	}
	// Members of another organization cannot read it.
	if rec := get(otherUsers["owner"], ""); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("other org: %d", rec.Code)
	}

	if rec := sendLogo(admin, http.MethodPut, branding.TypePNG, img.Bytes()); rec.Code != http.StatusOK {
		t.Fatalf("png logo: %d %s", rec.Code, rec.Body)
	}
	if rec := get(viewer, ""); rec.Header().Get("Content-Type") != branding.TypePNG || !bytes.Equal(rec.Body.Bytes(), img.Bytes()) {
		t.Errorf("png served as %s", rec.Header().Get("Content-Type"))
	}

	// /me carries the branding for the organization switcher, and the number of domains.
	if _, err := pool.Exec(context.Background(), `INSERT INTO domains (org_id, name) VALUES ($1, 'a.example'), ($1, 'b.example')`, orgID); err != nil {
		t.Fatal(err)
	}
	var me struct {
		Orgs []myOrg `json:"orgs"`
	}
	if code, body := doJSON(t, h, viewer, http.MethodGet, "/api/v1/me", ``, &me); code != http.StatusOK || len(me.Orgs) != 1 ||
		me.Orgs[0].BrandColor == nil || me.Orgs[0].LogoURL == nil || me.Orgs[0].Domains != 2 {
		t.Errorf("me: %d %s", code, body)
	}

	if rec := sendLogo(viewer, http.MethodDelete, "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("viewer delete: %d, want 403", rec.Code)
	}
	if code, out := do(t, h, admin, http.MethodDelete, base+"/logo", ``); code != http.StatusOK || out["logo_url"] != nil {
		t.Errorf("delete: %d %v", code, out)
	}
	if code, out := do(t, h, admin, http.MethodPatch, base+"/", `{"brand_color":null}`); code != http.StatusOK || out["brand_color"] != nil {
		t.Errorf("reset colour: %d %v", code, out)
	}

	// Every change is in the audit log, without the image.
	var actions []string
	rows, err := pool.Query(context.Background(), `SELECT action FROM audit_events WHERE org_id = $1 ORDER BY id`, orgID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a string
		rows.Scan(&a)
		actions = append(actions, a)
	}
	if got := strings.Join(actions, ","); got != "org.update,org.update,org.update,org.logo_update,org.logo_update,org.logo_delete,org.update" {
		t.Errorf("audit = %s", got)
	}
}
