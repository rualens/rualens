package zitadel

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeAdmin implements the parts of the Zitadel admin API that ensureIdPs
// uses, including its rejection of updates that change nothing.
type fakeAdmin struct {
	mu      sync.Mutex
	next    int
	idps    map[string]map[string]any // id -> last body
	paths   map[string]string         // id -> create path
	offered map[string]bool
	policy  map[string]any
	creates int
	// users maps Zitadel user ids to emails.
	users map[string]string
	// Action targets by id and execution targets by condition.
	targets    map[string]map[string]any
	executions map[string][]any
	// loginV2 is the instance's login v2 feature; featurePuts counts its
	// updates.
	loginV2     map[string]any
	featurePuts int
	// The label policy, its uploaded assets by path and its activations.
	label       map[string]any
	assets      map[string]string
	activations int
	// The lockout and password complexity policies, as Zitadel sends them,
	// and how many times each was updated.
	lockout, complexity map[string]any
	policyPuts          map[string]int
}

func newFakeAdmin(t *testing.T) (*fakeAdmin, *client) {
	f := &fakeAdmin{
		idps:    map[string]map[string]any{},
		paths:   map[string]string{},
		offered: map[string]bool{},
		policy:  map[string]any{"allowUsernamePassword": true, "allowRegister": true, "forceMfa": false},
		users:   map[string]string{},

		targets:    map[string]map[string]any{},
		executions: map[string][]any{},
		assets:     map[string]string{},

		lockout:    map[string]any{"isDefault": true},
		complexity: map[string]any{"minLength": "8", "hasUppercase": true, "hasLowercase": true, "hasNumber": true, "hasSymbol": true},
		policyPuts: map[string]int{},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, &client{http: srv.Client(), base: srv.URL, token: "pat"}
}

func (f *fakeAdmin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body map[string]any
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"message":%q}`, msg)
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/assets/v1/instance/policy/label/") && r.Method == http.MethodPost {
		_, hdr, err := r.FormFile("file")
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		f.assets[strings.TrimPrefix(p, "/assets/v1/instance/policy/label/")] = hdr.Header.Get("Content-Type")
		_, _ = w.Write([]byte("{}"))
		return
	}
	switch {
	case p == "/admin/v1/policies/label" && r.Method == http.MethodPut:
		f.label = body
		_, _ = w.Write([]byte("{}"))
	case p == "/admin/v1/policies/label/_activate" && r.Method == http.MethodPost:
		f.activations++
		_, _ = w.Write([]byte("{}"))
	case p == "/admin/v1/policies/lockout" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"policy": f.lockout})
	case p == "/admin/v1/policies/password/complexity" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"policy": f.complexity})
	case (p == "/admin/v1/policies/password/lockout" || p == "/admin/v1/policies/password/complexity") && r.Method == http.MethodPut:
		if p == "/admin/v1/policies/password/lockout" {
			f.lockout = body
		} else {
			f.complexity = body
		}
		f.policyPuts[p]++
		_, _ = w.Write([]byte("{}"))
	case p == "/admin/v1/policies/login" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"policy": f.policy})
	case p == "/admin/v1/policies/login" && r.Method == http.MethodPut:
		if maps.Equal(body, f.policy) {
			fail(http.StatusBadRequest, "Default Login Policy has not been changed")
			return
		}
		f.policy = body
		_, _ = w.Write([]byte("{}"))
	case p == "/admin/v1/policies/login/idps" && r.Method == http.MethodPost:
		id, _ := body["idpId"].(string)
		if f.offered[id] {
			fail(http.StatusConflict, "already exists")
			return
		}
		f.offered[id] = true
		_, _ = w.Write([]byte("{}"))
	case strings.HasPrefix(p, "/admin/v1/policies/login/idps/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(p, "/admin/v1/policies/login/idps/")
		if !f.offered[id] {
			fail(http.StatusNotFound, "not found")
			return
		}
		delete(f.offered, id)
		_, _ = w.Write([]byte("{}"))
	case strings.HasPrefix(p, "/v2/users/") && r.Method == http.MethodGet:
		email, ok := f.users[strings.TrimPrefix(p, "/v2/users/")]
		if !ok {
			fail(http.StatusNotFound, "User not found")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"human": map[string]any{
			"email": map[string]any{"email": email}}}})
	case p == "/v2/features/instance" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"loginV2": f.loginV2})
	case p == "/v2/features/instance" && r.Method == http.MethodPut:
		f.featurePuts++
		f.loginV2, _ = body["loginV2"].(map[string]any)
		_, _ = w.Write([]byte("{}"))
	case p == "/v2/users" && r.Method == http.MethodPost:
		q, _ := json.Marshal(body["queries"])
		var res []map[string]string
		if strings.Contains(string(q), `"userName":"login-client"`) {
			res = append(res, map[string]string{"userId": "login-client-id"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": res})
	case p == "/v2/actions/targets" && r.Method == http.MethodPost:
		f.next++
		id := fmt.Sprintf("target-%d", f.next)
		body["signingKey"] = "key-" + id
		f.targets[id] = body
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "signingKey": "key-" + id})
	case strings.HasPrefix(p, "/v2/actions/targets/"):
		id := strings.TrimPrefix(p, "/v2/actions/targets/")
		t, ok := f.targets[id]
		if !ok {
			fail(http.StatusNotFound, "Target not found")
			return
		}
		if r.Method == http.MethodPost {
			body["signingKey"] = t["signingKey"]
			f.targets[id] = body
			_, _ = w.Write([]byte("{}"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"target": t})
	case p == "/v2/actions/executions" && r.Method == http.MethodPut:
		cond, _ := json.Marshal(body["condition"])
		f.executions[string(cond)], _ = body["targets"].([]any)
		_, _ = w.Write([]byte("{}"))
	case strings.HasPrefix(p, "/admin/v1/idps/templates/") && r.Method == http.MethodGet:
		if _, ok := f.idps[strings.TrimPrefix(p, "/admin/v1/idps/templates/")]; !ok {
			fail(http.StatusNotFound, "not found")
			return
		}
		_, _ = w.Write([]byte("{}"))
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/admin/v1/idps/"):
		f.next++
		f.creates++
		id := fmt.Sprintf("idp-%d", f.next)
		f.idps[id], f.paths[id] = body, p
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	case r.Method == http.MethodPut && strings.HasPrefix(p, "/admin/v1/idps/"):
		i := strings.LastIndex(p, "/")
		id := p[i+1:]
		if _, ok := f.idps[id]; !ok || f.paths[id] != p[:i] {
			fail(http.StatusNotFound, "not found")
			return
		}
		prev, _ := json.Marshal(f.idps[id])
		next, _ := json.Marshal(body)
		if string(prev) == string(next) {
			fail(http.StatusBadRequest, "No changes")
			return
		}
		f.idps[id] = body
		_, _ = w.Write([]byte("{}"))
	default:
		fail(http.StatusNotFound, "unexpected "+r.Method+" "+p)
	}
}

func TestEnsureIdPs(t *testing.T) {
	ctx := context.Background()
	f, c := newFakeAdmin(t)
	google := IdP{Kind: IdPGoogle, Name: "Google", ClientID: "g", ClientSecret: "gs"}
	entra := IdP{Kind: IdPEntra, Name: "Microsoft", ClientID: "e", ClientSecret: "es", TenantID: "tenant"}
	oidc := IdP{Kind: IdPOIDC, Name: "Keycloak", ClientID: "k", ClientSecret: "ks",
		Issuer: "https://kc.example.com/realms/x", Scopes: []string{"openid", "email"}}

	ids, err := c.ensureIdPs(ctx, []IdP{google, entra, oidc}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 || len(f.offered) != 3 {
		t.Fatalf("ids = %v, offered = %v", ids, f.offered)
	}
	if f.paths[ids[IdPEntra]] != "/admin/v1/idps/azure" || f.paths[ids[IdPOIDC]] != "/admin/v1/idps/generic_oidc" {
		t.Errorf("paths = %v", f.paths)
	}
	if tenant := f.idps[ids[IdPEntra]]["tenant"].(map[string]any); tenant["tenantId"] != "tenant" {
		t.Errorf("entra tenant = %v", tenant)
	}
	if f.idps[ids[IdPOIDC]]["issuer"] != oidc.Issuer {
		t.Errorf("oidc body = %v", f.idps[ids[IdPOIDC]])
	}
	if f.policy["allowExternalIdp"] != true || f.policy["allowUsernamePassword"] != true || f.policy["allowRegister"] != true {
		t.Errorf("policy = %v", f.policy)
	}

	// A rerun changes nothing and creates nothing.
	again, err := c.ensureIdPs(ctx, []IdP{google, entra, oidc}, ids, false)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(again, ids) || f.creates != 3 {
		t.Fatalf("rerun ids = %v, creates = %d", again, f.creates)
	}

	// Changed credentials update the provider in place.
	oidc.ClientSecret = "rotated"
	if _, err := c.ensureIdPs(ctx, []IdP{google, entra, oidc}, ids, false); err != nil {
		t.Fatal(err)
	}
	if f.idps[ids[IdPOIDC]]["clientSecret"] != "rotated" || f.creates != 3 {
		t.Errorf("oidc not updated: %v", f.idps[ids[IdPOIDC]])
	}

	// Dropping a provider withdraws it from the login page but keeps it.
	got, err := c.ensureIdPs(ctx, []IdP{entra}, ids, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || f.offered[ids[IdPGoogle]] || f.offered[ids[IdPOIDC]] || !f.offered[ids[IdPEntra]] {
		t.Errorf("got = %v, offered = %v", got, f.offered)
	}
	if _, ok := f.idps[ids[IdPGoogle]]; !ok {
		t.Error("withdrawn provider was deleted")
	}
	if f.policy["allowUsernamePassword"] != false {
		t.Errorf("idp only: policy = %v", f.policy)
	}

	// A provider deleted in the console is created again.
	delete(f.idps, ids[IdPEntra])
	delete(f.offered, ids[IdPEntra])
	got, err = c.ensureIdPs(ctx, []IdP{entra}, ids, false)
	if err != nil {
		t.Fatal(err)
	}
	if got[IdPEntra] == ids[IdPEntra] || !f.offered[got[IdPEntra]] {
		t.Errorf("entra not recreated: %v", got)
	}

	// Without providers, password login comes back even in IdP-only mode.
	if _, err := c.ensureIdPs(ctx, nil, got, true); err != nil {
		t.Fatal(err)
	}
	if f.policy["allowUsernamePassword"] != true || len(f.offered) != 0 {
		t.Errorf("policy = %v, offered = %v", f.policy, f.offered)
	}
}

func TestEnsureIdPsReturnsCreatedOnError(t *testing.T) {
	_, c := newFakeAdmin(t)
	idps := []IdP{
		{Kind: IdPGoogle, Name: "Google", ClientID: "g", ClientSecret: "gs"},
		{Kind: "unknown", Name: "Broken"},
	}
	// The id recorded for the second provider belongs to the Google one, so
	// updating it fails after Google is in place.
	ids, err := c.ensureIdPs(context.Background(), idps[:1], nil, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ensureIdPs(context.Background(), idps, map[string]string{IdPGoogle: ids[IdPGoogle], "unknown": ids[IdPGoogle]}, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	if got[IdPGoogle] != ids[IdPGoogle] {
		t.Errorf("got = %v", got)
	}
}

func TestConfirmUsers(t *testing.T) {
	f, c := newFakeAdmin(t)
	f.users["1"] = "Admin@Example.com"
	f.users["2"] = "someone@example.com"
	got, err := c.confirmUsers(context.Background(), map[string]string{
		"1":   "admin@example.com", // same user, email case differs
		"2":   "other@example.com", // same id, another person
		"3":   "ghost@example.com", // not in this instance
		"a/b": "x@example.com",     // never sent as a path
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "1" {
		t.Errorf("confirmed = %v", got)
	}
}

func TestEnsureActions(t *testing.T) {
	ctx := context.Background()
	f, c := newFakeAdmin(t)
	a, err := c.ensureActions(ctx, "http://rualens-api:8000/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Events.SigningKey == "" || a.Claims.SigningKey == "" || a.Registration.SigningKey == "" ||
		a.Events.ID == a.Claims.ID || a.Registration.ID == a.Events.ID || a.LoginClientID != "login-client-id" {
		t.Fatalf("actions = %+v", a)
	}
	if ep := f.targets[a.Claims.ID]["endpoint"]; ep != "http://rualens-api:8000/api/v1/zitadel/actions/claims" {
		t.Errorf("claims endpoint = %v", ep)
	}
	if _, ok := f.targets[a.Claims.ID]["restCall"]; !ok {
		t.Errorf("claims target is not a call: %v", f.targets[a.Claims.ID])
	}
	if _, ok := f.targets[a.Events.ID]["restWebhook"]; !ok {
		t.Errorf("events target is not a webhook: %v", f.targets[a.Events.ID])
	}
	reg := f.targets[a.Registration.ID]
	if hook, _ := reg["restWebhook"].(map[string]any); hook["interruptOnError"] != true ||
		reg["endpoint"] != "http://rualens-api:8000/api/v1/zitadel/actions/registration" {
		t.Errorf("registration target = %v", reg)
	}
	if hook, _ := f.targets[a.Events.ID]["restWebhook"].(map[string]any); hook["interruptOnError"] != false {
		t.Errorf("events target interrupts: %v", f.targets[a.Events.ID])
	}
	if len(f.executions) != 7 {
		t.Errorf("executions = %v", f.executions)
	}
	for cond, targets := range f.executions {
		want := a.Events.ID
		switch {
		case strings.Contains(cond, "function"):
			want = a.Claims.ID
		case strings.Contains(cond, `"request"`):
			want = a.Registration.ID
		}
		if len(targets) != 1 || targets[0] != want {
			t.Errorf("execution %s -> %v, want %s", cond, targets, want)
		}
	}

	// A rerun updates the targets in place and keeps their keys.
	again, err := c.ensureActions(ctx, "http://api:8000", a)
	if err != nil {
		t.Fatal(err)
	}
	if *again != *a || len(f.targets) != 3 {
		t.Fatalf("rerun = %+v, targets = %v", again, f.targets)
	}
	if ep := f.targets[a.Events.ID]["endpoint"]; ep != "http://api:8000/api/v1/zitadel/actions/events" {
		t.Errorf("events endpoint after update = %v", ep)
	}

	// A target deleted in the console is created again.
	delete(f.targets, a.Claims.ID)
	again, err = c.ensureActions(ctx, "http://api:8000", a)
	if err != nil {
		t.Fatal(err)
	}
	if again.Claims.ID == a.Claims.ID || again.Events != a.Events {
		t.Errorf("after deletion = %+v", again)
	}
}
