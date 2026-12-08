package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/rualens/rualens/core/internal/audit"
	"github.com/rualens/rualens/core/internal/auth"
)

// auditActions names the audit action of every route that changes an
// organization, by method and route pattern. TestAuditCoverage checks that
// every mutating route is listed.
var auditActions = map[string]string{
	"PATCH /api/v1/orgs/{orgID}/":                                              "org.update",
	"DELETE /api/v1/orgs/{orgID}/":                                             "org.delete",
	"PUT /api/v1/orgs/{orgID}/logo":                                            "org.logo_update",
	"DELETE /api/v1/orgs/{orgID}/logo":                                         "org.logo_delete",
	"PATCH /api/v1/orgs/{orgID}/settings/retention":                            "settings.retention_update",
	"PATCH /api/v1/orgs/{orgID}/settings/privacy":                              "settings.privacy_update",
	"PATCH /api/v1/orgs/{orgID}/members/{userID}":                              "member.update",
	"DELETE /api/v1/orgs/{orgID}/members/{userID}":                             "member.remove",
	"POST /api/v1/orgs/{orgID}/invitations":                                    "invitation.create",
	"DELETE /api/v1/orgs/{orgID}/invitations/{invitationID}":                   "invitation.delete",
	"POST /api/v1/orgs/{orgID}/invitations/{invitationID}/resend":              "invitation.resend",
	"POST /api/v1/orgs/{orgID}/group-mappings":                                 "group_mapping.create",
	"PATCH /api/v1/orgs/{orgID}/group-mappings/{mappingID}":                    "group_mapping.update",
	"DELETE /api/v1/orgs/{orgID}/group-mappings/{mappingID}":                   "group_mapping.delete",
	"POST /api/v1/orgs/{orgID}/api-tokens":                                     "api_token.create",
	"DELETE /api/v1/orgs/{orgID}/api-tokens/{tokenID}":                         "api_token.revoke",
	"POST /api/v1/orgs/{orgID}/domains":                                        "domain.create",
	"POST /api/v1/orgs/{orgID}/domains/bulk":                                   "domain.bulk_add",
	"DELETE /api/v1/orgs/{orgID}/domains/{domainID}":                           "domain.delete",
	"POST /api/v1/orgs/{orgID}/domains/{domainID}/dns/apply":                   "dns_record.apply",
	"POST /api/v1/orgs/{orgID}/domains/{domainID}/rollout/apply":               "rollout.apply",
	"POST /api/v1/orgs/{orgID}/domains/{domainID}/dkim-selectors":              "dkim_selector.create",
	"DELETE /api/v1/orgs/{orgID}/domains/{domainID}/dkim-selectors/{selector}": "dkim_selector.delete",
	"POST /api/v1/orgs/{orgID}/dns-connections":                                "dns_connection.create",
	"PATCH /api/v1/orgs/{orgID}/dns-connections/{connectionID}":                "dns_connection.update",
	"DELETE /api/v1/orgs/{orgID}/dns-connections/{connectionID}":               "dns_connection.delete",
	"POST /api/v1/orgs/{orgID}/dns-connections/{connectionID}/check":           "dns_connection.check",
	"POST /api/v1/orgs/{orgID}/approved-senders":                               "approved_sender.create",
	"DELETE /api/v1/orgs/{orgID}/approved-senders/{approvalID}":                "approved_sender.delete",
	"POST /api/v1/orgs/{orgID}/sources":                                        "source.create",
	"POST /api/v1/orgs/{orgID}/sources/oauth/{kind}":                           "source.oauth_start",
	"PATCH /api/v1/orgs/{orgID}/sources/{sourceID}":                            "source.update",
	"DELETE /api/v1/orgs/{orgID}/sources/{sourceID}":                           "source.delete",
	"POST /api/v1/orgs/{orgID}/sources/{sourceID}/test":                        "source.test",
	"POST /api/v1/orgs/{orgID}/sources/{sourceID}/sync":                        "source.sync",
	"POST /api/v1/orgs/{orgID}/notification-channels":                          "channel.create",
	"PATCH /api/v1/orgs/{orgID}/notification-channels/{channelID}":             "channel.update",
	"DELETE /api/v1/orgs/{orgID}/notification-channels/{channelID}":            "channel.delete",
	"POST /api/v1/orgs/{orgID}/notification-channels/{channelID}/test":         "channel.test",
	"PATCH /api/v1/orgs/{orgID}/alert-rules/{type}":                            "alert_rule.update",
	"POST /api/v1/orgs/{orgID}/uploads":                                        "report.upload",
}

// auditTargetFields names the request body field that identifies the target
// of actions whose response has no id.
var auditTargetFields = map[string]string{
	"dkim_selector.create": "selector",
}

// auditResponseLimit bounds the response bytes kept to find the id of a
// created target.
const auditResponseLimit = 64 << 10

// isMutation reports whether a method changes state.
func isMutation(method string) bool {
	return method == http.MethodPost || method == http.MethodPatch || method == http.MethodPut || method == http.MethodDelete
}

// audited records an audit event for every successful request that changes
// the organization in the URL. The event names the action of the route, the
// target (the id of what was created, or the last URL parameter), the URL
// parameters and the JSON body, sanitized by audit.Sanitize.
//
// The event is written once the handler succeeded, so a request that fails
// changes nothing and records nothing.
func (s *Server) audited(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isMutation(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		var body []byte
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.Header.Get("Content-Type") == "" {
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
			if err != nil {
				writeError(w, r, badRequest("invalid JSON body: %v", err))
				return
			}
			body = b
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
		rec := &auditRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status >= 400 {
			return
		}
		pattern := r.Method + " " + chi.RouteContext(r.Context()).RoutePattern()
		action, ok := auditActions[pattern]
		if !ok {
			// chi reports the root of a subrouter without its trailing
			// slash, while route walking lists it with one.
			action, ok = auditActions[pattern+"/"]
		}
		if !ok {
			slog.Error("audit: no action for route", "route", pattern)
			return
		}
		s.recordAudit(r.Context(), orgFrom(r.Context()).ID, requestActor(r.Context()), action,
			auditTarget(r, action, body, rec.body.Bytes()), auditDetails(r, action, body, rec.body.Bytes()), clientIP(r))
	})
}

// recordAudit records an event, logging a failure: the change it describes
// has already been made.
func (s *Server) recordAudit(ctx context.Context, orgID uuid.UUID, actor audit.Actor, action, target string,
	details map[string]any, ip *netip.Addr) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := audit.Record(ctx, s.db, orgID, actor, action, target, details, ip); err != nil {
		slog.Error("audit: record event", "org", orgID, "action", action, "request_id", middleware.GetReqID(ctx), "err", err)
	}
}

// requestActor returns who makes a request: the API token, or the user.
func requestActor(ctx context.Context) audit.Actor {
	if t := tokenFrom(ctx); t != nil {
		return audit.Actor{TokenID: &t.ID, Name: t.Name}
	}
	if u := auth.UserFrom(ctx); u != nil {
		return audit.Actor{UserID: &u.ID, Name: u.Email}
	}
	return audit.Actor{}
}

// clientIP returns the client address, as set by middleware.RealIP.
func clientIP(r *http.Request) *netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	ip = ip.Unmap()
	return &ip
}

func auditTarget(r *http.Request, action string, body, response []byte) string {
	if field, ok := auditTargetFields[action]; ok {
		var in map[string]any
		if json.Unmarshal(body, &in) == nil {
			if v, ok := in[field].(string); ok {
				return v
			}
		}
	}
	if strings.HasSuffix(action, ".create") {
		var out struct {
			ID any `json:"id"`
		}
		if json.Unmarshal(response, &out) == nil && out.ID != nil {
			if id, ok := out.ID.(string); ok {
				return id
			}
		}
	}
	params := chi.RouteContext(r.Context()).URLParams
	if n := len(params.Keys); n > 0 && params.Keys[n-1] != "orgID" {
		return params.Values[n-1]
	}
	return ""
}

func auditDetails(r *http.Request, action string, body, response []byte) map[string]any {
	d := map[string]any{}
	params := chi.RouteContext(r.Context()).URLParams
	p := map[string]any{}
	for i, k := range params.Keys {
		if k != "orgID" && k != "*" {
			p[k] = params.Values[i]
		}
	}
	if len(p) > 0 {
		d["params"] = p
	}
	var in any
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &in) == nil {
		d["request"] = in
	}
	if action == "report.upload" {
		// The upload is multipart: record the files and what they held.
		var out struct {
			Files []struct {
				File     string `json:"file"`
				Outcomes []struct {
					Status string `json:"status"`
				} `json:"outcomes"`
			} `json:"files"`
		}
		if json.Unmarshal(response, &out) == nil {
			files := make([]map[string]any, len(out.Files))
			for i, f := range out.Files {
				statuses := map[string]int{}
				for _, o := range f.Outcomes {
					statuses[o.Status]++
				}
				files[i] = map[string]any{"file": f.File, "reports": statuses}
			}
			d["files"] = files
		}
	}
	return d
}

// auditRecorder keeps the status and the start of the body of a response.
type auditRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (a *auditRecorder) WriteHeader(code int) {
	if !a.wroteHeader {
		a.status, a.wroteHeader = code, true
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *auditRecorder) Write(b []byte) (int, error) {
	a.wroteHeader = true
	if room := auditResponseLimit - a.body.Len(); room > 0 {
		a.body.Write(b[:min(len(b), room)])
	}
	return a.ResponseWriter.Write(b)
}

func (a *auditRecorder) Unwrap() http.ResponseWriter { return a.ResponseWriter }
