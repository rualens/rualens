// Package api implements the HTTP API used by the web UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rualens/rualens/core/internal/alerts"
	"github.com/rualens/rualens/core/internal/apimsg"
	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/crypto"
	"github.com/rualens/rualens/core/internal/dnscheck"
	"github.com/rualens/rualens/core/internal/dnsprovider"
	"github.com/rualens/rualens/core/internal/ingest"
	"github.com/rualens/rualens/core/internal/instance"
	"github.com/rualens/rualens/core/internal/jobs"
	"github.com/rualens/rualens/core/internal/notify"
	"github.com/rualens/rualens/core/internal/settings"
	"github.com/rualens/rualens/core/internal/sources"
	"github.com/rualens/rualens/core/internal/tokens"
	"github.com/rualens/rualens/core/internal/version"
)

type Server struct {
	cfg      *config.Config
	db       *pgxpool.Pool
	auth     *auth.Authenticator
	box      *crypto.Box
	jobs     *jobs.Client
	ingestor *ingest.Ingestor
	// mailer sends through the SMTP server of the instance settings.
	mailer   *notify.Mailer
	renderer *notify.Renderer
	webhooks *notify.WebhookSender
	// emails queues outgoing email; tests replace it.
	emails emailQueue
	// redactions queues the redaction of stored failure reports; tests
	// replace it.
	redactions redactionQueue
	// queues reports the state of the task queues; nil in tests.
	queues   queueInspector
	alerts   *alerts.Registry
	sources  *sources.Registry
	settings *settings.Store
	// instance holds the settings every organization shares.
	instance *instance.Store
	// fetch retrieves documents domains publish, such as MTA-STS policies;
	// tests replace it.
	fetch *http.Client
	// dnsClient sends the requests to DNS provider APIs.
	dnsClient *http.Client
	// resolver answers the DNS checks; tests replace it.
	resolver dnscheck.SPFResolver
	// limiter counts the requests of rate-limited endpoints; nil limits
	// nothing.
	limiter rateLimiter
}

type emailQueue interface {
	EnqueueEmail(ctx context.Context, msg notify.Message) error
}

type queueInspector interface {
	Queues(ctx context.Context) ([]jobs.Queue, error)
}

type redactionQueue interface {
	EnqueueRedactForensic(ctx context.Context, orgID uuid.UUID) error
}

// New returns a server. st holds the instance settings; nil makes one, for
// tests.
func New(cfg *config.Config, db *pgxpool.Pool, a *auth.Authenticator, box *crypto.Box, jc *jobs.Client, in *ingest.Ingestor,
	st *instance.Store, wh *notify.WebhookSender, ar *alerts.Registry, reg *sources.Registry) *Server {
	if st == nil {
		st = instance.NewStore(db, box, instance.Groups()...)
	}
	s := &Server{cfg: cfg, db: db, auth: a, box: box, jobs: jc, ingestor: in, mailer: notify.NewMailerFrom(st.SMTPConfig),
		renderer: notify.NewRendererFrom(cfg.PublicURL, st.LocaleFunc()), webhooks: wh, alerts: ar, sources: reg, settings: settings.New(db),
		fetch: dnscheck.HTTPClient(), dnsClient: dnsprovider.HTTPClient(cfg.DNSAllowPrivate), resolver: net.DefaultResolver, instance: st}
	if jc != nil {
		s.emails, s.redactions, s.queues = jc, jc, jc
	}
	return s
}

// Handler returns the HTTP handler serving the API.
func (s *Server) Handler() http.Handler {
	return s.routes(s.authenticate)
}

// routes builds the router; authn authenticates the caller of every route
// that needs a user (tests replace it).
func (s *Server) routes(authn func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, requestLogger, middleware.Recoverer, securityHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Get("/readyz", s.handle(s.ready))

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/config", s.handle(s.publicConfig))
		r.Get("/openapi.yaml", s.handle(s.openAPI))
		// The provider redirects the browser here, without an access token.
		r.Get("/oauth/callback", s.oauthCallback)
		// Called by Zitadel action targets; requests are signed.
		r.Post("/zitadel/actions/events", s.handle(s.zitadelActionEvents))
		r.Post("/zitadel/actions/claims", s.handle(s.zitadelActionClaims))
		r.Post("/zitadel/actions/registration", s.handle(s.zitadelActionRegistration))

		r.Group(func(r chi.Router) {
			r.Use(authn)
			r.With(requireUser).Get("/me", s.handle(s.me))
			r.With(requireUser).Patch("/me", s.handle(s.updateMe))
			r.With(requireUser).Post("/orgs", s.handle(s.createOrg))
			r.With(requireUser).Post("/invitations/{invitationID}/accept", s.handle(s.acceptInvitation))
			r.With(requireUser).Post("/invitations/{invitationID}/decline", s.handle(s.declineInvitation))

			r.Route("/instance", func(r chi.Router) {
				r.Use(requireUser, s.instanceAccess)
				r.Get("/admins", s.handle(s.listInstanceAdmins))
				r.Post("/admins", s.handle(s.addInstanceAdmin))
				r.Patch("/admins/{userID}", s.handle(s.updateInstanceAdmin))
				r.Delete("/admins/{userID}", s.handle(s.removeInstanceAdmin))
				r.Patch("/admin-email", s.handle(s.updateAdminEmail))
				r.Get("/audit-log", s.handle(s.listInstanceAuditLog))
				r.Get("/update", s.handle(s.getUpdate))
				r.Get("/status", s.handle(s.getStatus))
				r.Get("/settings/{group}", s.handle(s.getInstanceSettings))
				r.Put("/settings/{group}", s.handle(s.saveInstanceSettings))
				r.Delete("/settings/{group}", s.handle(s.resetInstanceSettings))
				r.With(s.limit(limitTests)).Post("/settings/smtp/test", s.handle(s.testSMTP))
			})

			r.Route("/orgs/{orgID}", func(r chi.Router) {
				r.Use(s.orgAccess, s.audited)
				r.Get("/", s.handle(s.getOrg))
				r.With(requireUser, requireRole(roleAdmin)).Patch("/", s.handle(s.updateOrg))
				r.With(requireUser, requireRole(roleOwner)).Delete("/", s.handle(s.deleteOrg))
				r.Get("/logo", s.handle(s.getLogo))
				r.With(requireUser, requireRole(roleAdmin)).Put("/logo", s.handle(s.putLogo))
				r.With(requireUser, requireRole(roleAdmin)).Delete("/logo", s.handle(s.deleteLogo))

				r.Get("/settings/retention", s.handle(s.getRetention))
				r.With(requireUser, requireRole(roleOwner)).Patch("/settings/retention", s.handle(s.updateRetention))
				r.Get("/settings/privacy", s.handle(s.getPrivacy))
				r.With(requireUser, requireRole(roleOwner)).Patch("/settings/privacy", s.handle(s.updatePrivacy))

				r.Get("/members", s.handle(s.listMembers))
				r.With(requireUser, requireRole(roleOwner)).Patch("/members/{userID}", s.handle(s.updateMember))
				r.With(requireUser).Delete("/members/{userID}", s.handle(s.removeMember))
				r.With(requireUser, requireRole(roleAdmin)).Post("/invitations", s.handle(s.createInvitation))
				r.With(requireUser, requireRole(roleAdmin)).Delete("/invitations/{invitationID}", s.handle(s.deleteInvitation))
				r.With(requireUser, requireRole(roleAdmin)).Post("/invitations/{invitationID}/resend", s.handle(s.resendInvitation))
				r.Get("/group-mappings", s.handle(s.listGroupMappings))
				r.With(requireUser, requireRole(roleOwner)).Post("/group-mappings", s.handle(s.createGroupMapping))
				r.With(requireUser, requireRole(roleOwner)).Patch("/group-mappings/{mappingID}", s.handle(s.updateGroupMapping))
				r.With(requireUser, requireRole(roleOwner)).Delete("/group-mappings/{mappingID}", s.handle(s.deleteGroupMapping))
				r.With(requireRole(roleAdmin)).Get("/audit-log", s.handle(s.listAuditLog))
				r.With(requireUser, requireRole(roleAdmin)).Get("/api-tokens", s.handle(s.listAPITokens))
				r.With(requireUser, requireRole(roleAdmin)).Post("/api-tokens", s.handle(s.createAPIToken))
				r.With(requireUser, requireRole(roleAdmin)).Delete("/api-tokens/{tokenID}", s.handle(s.revokeAPIToken))

				r.Get("/domains", s.handle(s.listDomains))
				r.With(requireRole(roleAdmin)).Post("/domains", s.handle(s.createDomain))
				r.With(requireRole(roleAdmin)).Post("/domains/bulk", s.handle(s.addDomainsBulk))
				r.With(requireRole(roleAdmin)).Delete("/domains/{domainID}", s.handle(s.deleteDomain))
				r.With(s.limit(limitDNS)).Get("/domains/{domainID}/dns", s.handle(s.checkDomainDNS))
				r.Get("/domains/{domainID}/dns/history", s.handle(s.dnsHistory))
				r.With(requireRole(roleAdmin), s.limit(limitDNS)).Post("/domains/{domainID}/dns/apply", s.handle(s.applyDNSFix))
				r.With(s.limit(limitDNS)).Get("/domains/{domainID}/spf", s.handle(s.analyzeDomainSPF))
				r.Get("/domains/{domainID}/onboarding", s.handle(s.getDomainOnboarding))
				r.Get("/domains/{domainID}/rollout", s.handle(s.domainRollout))
				r.With(requireRole(roleAdmin), s.limit(limitDNS)).Post("/domains/{domainID}/rollout/apply", s.handle(s.applyRolloutStep))
				r.With(requireRole(roleAdmin)).Post("/domains/{domainID}/dkim-selectors", s.handle(s.addDKIMSelector))
				r.With(requireRole(roleAdmin)).Delete("/domains/{domainID}/dkim-selectors/{selector}", s.handle(s.deleteDKIMSelector))

				r.Get("/dns-providers", s.handle(s.listDNSProviders))
				r.Get("/dns-connections", s.handle(s.listDNSConnections))
				r.With(requireRole(roleAdmin), s.limit(limitTests)).Post("/dns-connections", s.handle(s.createDNSConnection))
				r.With(requireRole(roleAdmin), s.limit(limitTests)).Patch("/dns-connections/{connectionID}", s.handle(s.updateDNSConnection))
				r.With(requireRole(roleAdmin)).Delete("/dns-connections/{connectionID}", s.handle(s.deleteDNSConnection))
				r.With(requireRole(roleAdmin), s.limit(limitTests)).Post("/dns-connections/{connectionID}/check", s.handle(s.checkDNSConnection))

				r.Get("/senders", s.handle(s.listSenders))
				r.Get("/senders/{senderKey}", s.handle(s.getSender))
				r.Get("/approved-senders", s.handle(s.listApprovedSenders))
				r.With(requireRole(roleAdmin)).Post("/approved-senders", s.handle(s.createApprovedSender))
				r.With(requireRole(roleAdmin)).Delete("/approved-senders/{approvalID}", s.handle(s.deleteApprovedSender))

				r.Get("/sources", s.handle(s.listSources))
				r.With(requireRole(roleAdmin)).Post("/sources", s.handle(s.createSource))
				r.With(requireUser, requireRole(roleAdmin)).Post("/sources/oauth/{kind}", s.handle(s.startOAuth))
				r.With(requireRole(roleAdmin)).Patch("/sources/{sourceID}", s.handle(s.updateSource))
				r.With(requireRole(roleAdmin)).Delete("/sources/{sourceID}", s.handle(s.deleteSource))
				r.With(requireRole(roleAdmin), s.limit(limitTests)).Post("/sources/{sourceID}/test", s.handle(s.testSource))
				r.With(requireRole(roleAdmin), s.limit(limitSync)).Post("/sources/{sourceID}/sync", s.handle(s.syncSource))

				r.Get("/notification-channels", s.handle(s.listChannels))
				r.With(requireRole(roleAdmin)).Post("/notification-channels", s.handle(s.createChannel))
				r.With(requireRole(roleAdmin)).Patch("/notification-channels/{channelID}", s.handle(s.updateChannel))
				r.With(requireRole(roleAdmin)).Delete("/notification-channels/{channelID}", s.handle(s.deleteChannel))
				r.With(requireRole(roleAdmin), s.limit(limitTests)).Post("/notification-channels/{channelID}/test", s.handle(s.testChannel))

				r.Get("/alert-rules", s.handle(s.listAlertRules))
				r.With(requireRole(roleAdmin)).Patch("/alert-rules/{type}", s.handle(s.updateAlertRule))
				r.Get("/alerts", s.handle(s.listAlerts))
				r.Get("/alerts/{alertID}", s.handle(s.getAlert))

				r.With(requireRole(roleAdmin), s.limit(limitUploads)).Post("/uploads", s.handle(s.upload))

				r.Get("/reports", s.handle(s.listReports))
				r.Get("/reports/{reportID}", s.handle(s.getReport))
				r.Get("/reports/{reportID}/raw", s.handle(s.getReportRaw))
				r.Get("/forensic", s.handle(s.listForensic))
				r.Get("/forensic/{reportID}", s.handle(s.getForensic))
				r.Get("/tls-reports", s.handle(s.listTLSReports))
				r.Get("/tls-reports/{reportID}", s.handle(s.getTLSReport))
				r.Get("/tls-reports/{reportID}/raw", s.handle(s.getTLSReportRaw))

				r.Get("/stats/summary", s.handle(s.statsSummary))
				r.Get("/stats/timeseries", s.handle(s.statsTimeseries))
				r.Get("/dns-changes", s.handle(s.dnsChanges))
				r.Get("/stats/sources", s.handle(s.statsSources))
				r.Get("/stats/domains", s.handle(s.statsDomains))
				r.Get("/stats/tls", s.handle(s.statsTLS))
			})
		})
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { writeError(w, r, errNotFound) })
	return r
}

// ListenAndServe serves the API until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.cfg.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("api listening", "addr", s.cfg.ListenAddr)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) error {
	if err := s.db.Ping(r.Context()); err != nil {
		return &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "database unavailable"}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) publicConfig(w http.ResponseWriter, r *http.Request) error {
	clientID, err := s.auth.ClientID(r.Context())
	if err != nil {
		return err
	}
	email, err := s.emailEnabled(r.Context())
	if err != nil {
		return err
	}
	kinds, err := s.sources.Kinds(r.Context())
	if err != nil {
		return err
	}
	creation, err := s.instance.OrgCreation(r.Context())
	if err != nil {
		return err
	}
	registration, err := s.instance.RegistrationMode(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		"version": version.Version,
		"oidc": map[string]any{
			"issuer":    s.cfg.OIDC.Issuer,
			"client_id": clientID,
			"scopes":    s.cfg.OIDC.Scopes,
		},
		"features": map[string]any{
			"org_creation": creation == instance.OrgCreationEveryone,
			"email":        email,
			"source_kinds": kinds,
			"registration": registration,
		},
	})
}

// emailEnabled reports whether the instance has an SMTP server.
func (s *Server) emailEnabled(ctx context.Context) (bool, error) {
	return s.mailer.Enabled(ctx)
}

// --- errors ---

type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	// Key names the message in the UI's catalogs, under apiError, and Params
	// fill it; the UI shows Message when it does not know the key. Errors
	// that carry a third party's text have none.
	Key    string         `json:"key,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

var (
	errNotFound     = &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "not found", Key: "not_found"}
	errForbidden    = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "insufficient permissions", Key: "forbidden"}
	errUnauthorized = &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "authentication required"}
)

// badRequest reports a request that a client of the API, not a person,
// got wrong, such as malformed JSON; the UI shows its English message.
func badRequest(format string, args ...any) error {
	return &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: fmt.Sprintf(format, args...)}
}

// invalid reports a value a person entered that cannot be used, with a
// message the UI translates (see apimsg.New).
func invalid(key, text string, params ...any) error {
	return msgError(http.StatusBadRequest, "bad_request", apimsg.New(key, text, params...))
}

// conflict reports a request that the current state refuses, with a
// message the UI translates.
func conflict(key, text string, params ...any) error {
	return msgError(http.StatusConflict, "conflict", apimsg.New(key, text, params...))
}

// coded is an error with its own code, which is also the key of its
// message.
func coded(status int, code, text string, params ...any) *apiError {
	return msgError(status, code, apimsg.New(code, text, params...))
}

func msgError(status int, code string, m *apimsg.Error) *apiError {
	return &apiError{Status: status, Code: code, Message: m.Error(), Key: m.Key, Params: m.Params}
}

// invalidErr reports a validation error of another package as a bad
// request, with the key of its message when it has one.
func invalidErr(err error) *apiError {
	ae := &apiError{Status: http.StatusBadRequest, Code: "bad_request", Message: err.Error()}
	if m := apimsg.From(err); m != nil {
		ae.Key, ae.Params = m.Key, m.Params
	}
	return ae
}

type handlerFunc func(http.ResponseWriter, *http.Request) error

// handle adapts a handler returning an error, rendering errors as JSON.
func (s *Server) handle(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			writeError(w, r, err)
		}
	}
}

// writeError renders err as JSON. Errors other than apiError are logged and
// reported as internal errors without details.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		if !errors.Is(err, context.Canceled) {
			slog.Error("request failed", "method", r.Method, "path", r.URL.Path,
				"request_id", middleware.GetReqID(r.Context()), "err", err)
		}
		ae = &apiError{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error"}
	}
	_ = writeJSON(w, ae.Status, map[string]any{"error": ae})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

const maxJSONBody = 1 << 20

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	return nil
}

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return id, errNotFound
	}
	return id, nil
}

// securityHeaders sets the defaults of API responses, which are data: never
// sniffed, framed or allowed to load anything. Handlers that serve files set
// their own policy (see setDownloadHeaders and getLogo).
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			return
		}
		slog.Info("http request", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(), "request_id", middleware.GetReqID(r.Context()))
	})
}

// --- authentication and authorization ---

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || token == "" {
			writeError(w, r, errUnauthorized)
			return
		}
		if tokens.IsToken(token) {
			r, err := s.withAPIToken(r, token)
			if err != nil {
				writeError(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		u, err := s.auth.Authenticate(r.Context(), token)
		if err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) {
				slog.Debug("authentication failed", "err", err)
				err = errUnauthorized
			}
			writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
	})
}

type tokenCtxKey struct{}

// withAPIToken authenticates an API token and returns r carrying it. Requests
// with a token carry no user.
func (s *Server) withAPIToken(r *http.Request, value string) (*http.Request, error) {
	t, err := tokens.Authenticate(r.Context(), s.db, value)
	if errors.Is(err, tokens.ErrInvalid) {
		return r, errUnauthorized
	}
	if err != nil {
		return r, err
	}
	return r.WithContext(context.WithValue(r.Context(), tokenCtxKey{}, t)), nil
}

// tokenFrom returns the API token a request was authenticated with, or nil.
func tokenFrom(ctx context.Context) *tokens.Token {
	t, _ := ctx.Value(tokenCtxKey{}).(*tokens.Token)
	return t
}

// userID returns the ID of the user making a request, or nil for an API token.
func userID(ctx context.Context) *uuid.UUID {
	if u := auth.UserFrom(ctx); u != nil {
		return &u.ID
	}
	return nil
}

var errTokenForbidden = coded(http.StatusForbidden, "token_forbidden", "API tokens cannot use this endpoint; sign in instead")

// requireUser refuses requests made with an API token: tokens cannot manage
// people, tokens or the organization itself.
func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.UserFrom(r.Context()) == nil {
			writeError(w, r, errTokenForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type role int

const (
	roleViewer role = iota + 1
	roleAdmin
	roleOwner
)

func parseRole(s string) (role, bool) {
	switch s {
	case "viewer":
		return roleViewer, true
	case "admin":
		return roleAdmin, true
	case "owner":
		return roleOwner, true
	}
	return 0, false
}

type orgCtxKey struct{}

type orgAccess struct {
	ID   uuid.UUID
	Role role
}

func orgFrom(ctx context.Context) orgAccess {
	return ctx.Value(orgCtxKey{}).(orgAccess)
}

// orgAccess resolves the organization in the URL and the caller's role in it.
func (s *Server) orgAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orgID, err := pathUUID(r, "orgID")
		if err != nil {
			writeError(w, r, err)
			return
		}
		var roleName string
		if t := tokenFrom(r.Context()); t != nil {
			// A token reaches only its own organization.
			if t.OrgID != orgID {
				writeError(w, r, errNotFound)
				return
			}
			roleName = t.Role
		} else {
			err = s.db.QueryRow(r.Context(), `SELECT role FROM memberships WHERE org_id = $1 AND user_id = $2`,
				orgID, auth.UserFrom(r.Context()).ID).Scan(&roleName)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			// Do not reveal whether the organization exists.
			writeError(w, r, errNotFound)
			return
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		rl, _ := parseRole(roleName)
		ctx := context.WithValue(r.Context(), orgCtxKey{}, orgAccess{ID: orgID, Role: rl})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireRole(min role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if orgFrom(r.Context()).Role < min {
				writeError(w, r, errForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
