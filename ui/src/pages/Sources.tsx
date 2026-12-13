import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import clsx from "clsx";
import {
  CheckCircle2,
  Ellipsis,
  Mail,
  Pencil,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  TriangleAlert,
  Upload,
  X,
} from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import {
  Badge,
  Button,
  DocsLink,
  Dropdown,
  ErrorBox,
  Field,
  Input,
  MenuItem,
  Modal,
  PageHeader,
  Select,
  Spinner,
} from "../components/ui";
import { Switch } from "../components/ui/switch";
import { useConfirm } from "../lib/confirm";
import { api } from "../lib/api";
import { serviceLogo } from "../lib/brands";
import { fmtDate, fmtRelative } from "../lib/format";
import { useConfig, useDomains, useOrg } from "../lib/hooks";
import i18n, { msg, type MessageKey } from "../lib/i18n";
import { useDialogParam } from "../lib/navigation";
import {
  afterImport,
  defaultMoveTo,
  fmtInterval,
  fmtUntil,
  folderLabel,
  folderPresets,
  pollIntervals,
  sourceKindLabel,
  sourceStatus,
  startOAuth,
} from "../lib/sources";
import type {
  GraphSource,
  IMAPConfig,
  Source,
  SourceLink,
  SourceLinkReason,
} from "../lib/types";

type Kind = Source["kind"];

export default function SourcesPage() {
  const { t } = useTranslation();
  const { orgId, base, canAdmin } = useOrg();
  const kinds = useConfig().features.source_kinds as Kind[];
  // ?add=<kind> opens the form for a new source, ?edit=<id> for an existing one. The command palette links to ?add.
  const addParam = useDialogParam("add");
  const editParam = useDialogParam("edit");
  const importDialog = useDialogParam("import");
  const sources = useQuery({
    queryKey: ["sources", orgId],
    queryFn: () => api.get<Source[]>(`${base}/sources`),
    // Refresh while a fetch is running so its status updates.
    refetchInterval: (q) =>
      q.state.data?.some((s) => s.running) ? 3000 : false,
  });
  const editing = sources.data?.find((s) => s.id === editParam.value);
  const addKind = kinds.find((k) => k === addParam.value) ?? kinds[0];

  return (
    <>
      <PageHeader
        title={t("nav.sources")}
        description={
          <>
            {t("sourcesPage.description")}{" "}
            <DocsLink path="/guide/sources/">{t("sourcesPage.docs")}</DocsLink>
          </>
        }
        actions={
          canAdmin && (
            <>
              <Button onClick={() => importDialog.open()}>
                <Upload aria-hidden /> {t("sourcesPage.importFiles")}
              </Button>
              <Button variant="primary" onClick={() => addParam.open(kinds[0])}>
                <Plus aria-hidden /> {t("sourcesPage.add")}
              </Button>
            </>
          )
        }
      />
      <OAuthResult />
      {sources.error && <ErrorBox error={sources.error} />}
      {sources.isPending ? (
        <Spinner />
      ) : (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {sources.data?.map((s) => (
            <SourceCard
              key={s.id}
              source={s}
              onEdit={() => editParam.open(s.id)}
            />
          ))}
          {sources.data?.length === 0 && (
            <div className="flex flex-col items-start justify-center gap-3 rounded-xl border-[1.5px] border-dashed border-line-strong p-5">
              <ProviderIcon kind="imap" />
              <b className="font-medium">{t("sourcesPage.empty")}</b>
              <p className="text-sm text-ink-2">{t("sourcesPage.emptyHelp")}</p>
              {canAdmin && (
                <Button
                  size="sm"
                  variant="primary"
                  onClick={() => addParam.open(kinds[0])}
                >
                  <Plus className="size-3.5" aria-hidden /> {t("sourcesPage.add")}
                </Button>
              )}
            </div>
          )}
          <div className="flex flex-col items-start justify-center gap-3 rounded-xl border-[1.5px] border-dashed border-line-strong p-5">
            <span className="grid size-9.5 place-items-center rounded-[11px] border border-line bg-surface-2">
              <Upload className="size-4.5" aria-hidden />
            </span>
            <b className="font-medium">{t("sourcesPage.noMailbox")}</b>
            <p className="text-sm text-ink-2">{t("sourcesPage.noMailboxHelp")}</p>
            {canAdmin && (
              <Button size="sm" onClick={() => importDialog.open()}>
                {t("sourcesPage.importFiles")}
              </Button>
            )}
          </div>
        </div>
      )}
      {canAdmin && addParam.isOpen && (
        <SourceForm
          key={`new-${addKind}`}
          kind={addKind}
          kinds={kinds}
          onKind={(k) => addParam.open(k)}
          onClose={addParam.close}
        />
      )}
      {canAdmin && editing && (
        <SourceForm
          key={editing.id}
          kind={editing.kind}
          source={editing}
          onClose={editParam.close}
        />
      )}
    </>
  );
}

/** OAuthResult reports the outcome of a provider authorization, then clears it from the URL. */
function OAuthResult() {
  const { t } = useTranslation();
  const { orgId, base } = useOrg();
  const qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  // Read once: the parameters are removed from the URL below.
  const [result] = useState(() => ({
    connected: params.get("oauth_connected"),
    error: params.get("oauth_error"),
  }));

  useEffect(() => {
    const connected = params.get("oauth_connected");
    if (!connected && !params.has("oauth_error")) return;
    const p = new URLSearchParams(params);
    p.delete("oauth_connected");
    p.delete("oauth_error");
    setParams(p, { replace: true });
    if (connected) {
      // Start the first sync instead of waiting for the scheduler.
      void api
        .post(`${base}/sources/${connected}/sync`)
        .catch(() => {})
        .then(() => qc.invalidateQueries({ queryKey: ["sources", orgId] }));
    }
  }, [params, setParams, base, orgId, qc]);

  if (result.error) {
    return (
      <div className="mb-4">
        <ErrorBox error={t("sourcesPage.oauthError", { error: result.error })} />
      </div>
    );
  }
  if (!result.connected) return null;
  return (
    <p
      role="status"
      className="mb-4 flex items-start gap-2 rounded-md border border-line bg-surface p-3 text-sm"
    >
      <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" aria-hidden />
      <span>{t("sourcesPage.oauthConnected")}</span>
    </p>
  );
}

/** ProviderIcon is the logo of a source's provider, or an envelope for IMAP. */
function ProviderIcon({ kind, className }: { kind: Kind; className?: string }) {
  return (
    <span
      className={clsx(
        "grid size-9.5 shrink-0 place-items-center rounded-[11px] border border-line bg-surface-2",
        className,
      )}
    >
      {kind === "imap" ? (
        <Mail className="size-4.5" aria-hidden />
      ) : (
        <img
          src={serviceLogo(kind === "gmail" ? "gmail" : "microsoft")}
          alt=""
          className="size-4.5"
        />
      )}
    </span>
  );
}

/** mailboxLine says which mailbox a source reads. */
function mailboxLine(s: Source): string {
  if (s.kind === "imap")
    return `IMAP · ${s.config.host} · ${s.config.username}`;
  if (s.kind === "msgraph")
    return `Microsoft 365 · ${s.config.mailbox || s.account || i18n.t("sourcesPage.signedInMailbox")}`;
  return `Gmail${s.account ? ` · ${s.account}` : ""}`;
}

const linkReasons: Record<SourceLinkReason, MessageKey> = {
  reports: msg("sourcesPage.reason.reports"),
  rua: msg("sourcesPage.reason.rua"),
  manual: msg("sourcesPage.reason.manual"),
};
const linkReason = (r: SourceLinkReason) => i18n.t(linkReasons[r]);

/** linkWarning translates the warning of a link from its code, or returns the API's English text for an unknown one. */
const linkWarning = (l: SourceLink) =>
  l.warning_code === "no_recent_reports"
    ? i18n.t("sourcesPage.linkWarning.noRecentReports", {
        domain: l.warning_params?.domain ?? l.domain_name,
        days: l.warning_params?.days ?? 30,
      })
    : l.warning;

function CardItem({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-ink-3">{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  );
}

function SourceCard({
  source: s,
  onEdit,
}: {
  source: Source;
  onEdit: () => void;
}) {
  const { t } = useTranslation();
  const { orgId, base, canAdmin } = useOrg();
  const qc = useQueryClient();
  const invalidate = () =>
    qc.invalidateQueries({ queryKey: ["sources", orgId] });
  const sync = useMutation({
    mutationFn: () => api.post(`${base}/sources/${s.id}/sync`),
    onSuccess: () => {
      toast.success(t("sourcesPage.checking", { name: s.name }));
      void invalidate();
    },
    onError: (e) => toast.error(e.message),
  });
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/sources/${s.id}`),
    onSuccess: () => {
      toast.success(t("sourcesPage.deleted", { name: s.name }));
      void invalidate();
      void qc.invalidateQueries({ queryKey: ["domains", orgId] });
    },
  });
  const confirm = useConfirm();
  const reconnect = useMutation({
    mutationFn: () => startOAuth(base, s.kind, { source_id: s.id }),
    onError: (e) => toast.error(e.message),
  });
  const status = sourceStatus(s);
  const read =
    s.kind === "gmail"
      ? s.config.label || "INBOX"
      : s.config.folder || (s.kind === "imap" ? "INBOX" : "Inbox");
  const domains = s.domains.slice(0, 4);

  return (
    <div className="flex min-w-0 flex-col gap-3.5 rounded-xl bg-surface p-5">
      <div className="flex items-center gap-3">
        <ProviderIcon kind={s.kind} />
        <div className="min-w-0 flex-1">
          <div className="truncate font-medium">{s.name}</div>
          <div className="truncate text-xs text-ink-3" title={mailboxLine(s)}>
            {mailboxLine(s)}
          </div>
        </div>
        <Badge tone={status.tone}>{status.label}</Badge>
      </div>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-[13px]">
        <CardItem label={s.kind === "gmail" ? t("sourcesPage.label") : t("sourcesPage.folder")}>
          {folderLabel(read)}
          {s.config.move_to && (
            <span className="text-ink-3">
              {" "}
              → {folderLabel(s.config.move_to)}
            </span>
          )}
        </CardItem>
        <CardItem label={t("sourcesPage.afterImport")}>{afterImport(s.config)}</CardItem>
        {s.last_status === "error" && s.last_error && (
          <CardItem label={t("alertsPage.ev.lastError")}>
            <span className="break-words text-critical-ink">
              {s.last_error}
            </span>
          </CardItem>
        )}
        <CardItem label={t("alertsPage.ev.lastCheck")}>
          {s.last_run_at ? fmtRelative(s.last_run_at) : t("sourcesPage.notYet")}
        </CardItem>
        {s.last_status === "error" && (
          <CardItem label={t("alertsPage.ev.lastSuccess")}>
            {s.last_success_at ? fmtRelative(s.last_success_at) : t("alertsPage.ev.never")}
          </CardItem>
        )}
        <CardItem label={t("sourcesPage.nextCheck")}>
          {s.enabled
            ? t("sourcesPage.nextEvery", {
                when: s.running ? t("sourcesPage.runningNow") : fmtUntil(s.next_poll_at),
                interval: fmtInterval(s.poll_interval_seconds),
              })
            : t("sourcesPage.paused")}
        </CardItem>
        <CardItem label={t("sourcesPage.imported")}>
          {t("sourcesPage.reportCount", { count: s.reports_imported })}
        </CardItem>
        <CardItem label={t("alertsPage.ev.domains")}>
          {domains.length === 0 ? (
            <span className="text-ink-3">{t("sourcesPage.noneYet")}</span>
          ) : (
            <span className="flex flex-wrap gap-x-2 gap-y-0.5">
              {domains.map((l) => (
                <Link
                  key={l.domain_id}
                  to={`/o/${orgId}/domains/${l.domain_id}`}
                  className="max-w-full truncate hover:underline"
                  title={
                    linkWarning(l) ??
                    `${l.domain_name}: ${l.reasons.map(linkReason).join(", ")}`
                  }
                >
                  {l.warning && (
                    <TriangleAlert
                      className="mr-0.5 inline size-3.5 text-warning-ink"
                      aria-label={t("sourcesPage.warning")}
                    />
                  )}
                  {l.domain_name}
                </Link>
              ))}
              {s.domains.length > domains.length && (
                <span className="text-ink-3">
                  {t("sourcesPage.more", { count: s.domains.length - domains.length })}
                </span>
              )}
            </span>
          )}
        </CardItem>
      </dl>
      {canAdmin && (
        <div className="mt-auto flex flex-wrap items-center gap-2">
          {s.needs_reconnect && s.kind !== "imap" ? (
            <Button
              size="sm"
              variant="primary"
              onClick={() => reconnect.mutate()}
              loading={reconnect.isPending}
            >
              <RefreshCw className="size-3.5" aria-hidden /> {t("sourcesPage.reconnect")}
            </Button>
          ) : (
            <Button
              size="sm"
              onClick={() => sync.mutate()}
              loading={sync.isPending}
              disabled={!s.enabled || s.running}
            >
              <RefreshCw className="size-3.5" aria-hidden /> {t("sourcesPage.checkNow")}
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={onEdit}>
            <Pencil className="size-3.5" aria-hidden /> {t("sourcesPage.edit")}
          </Button>
          <Dropdown
            label={t("sourcesPage.moreActions", { name: s.name })}
            align="end"
            triggerClassName="ml-auto size-8 justify-center hover:bg-surface-2"
            trigger={<Ellipsis className="size-4" aria-hidden />}
          >
            {(close) => (
              <MenuItem
                icon={<Trash2 />}
                tone="danger"
                onClick={() => {
                  close();
                  confirm({
                    title: t("confirm.title.deleteSource"),
                    message: t("sourcesPage.deleteConfirm", { name: s.name }),
                    confirmLabel: t("confirm.delete"),
                    action: () => remove.mutateAsync(),
                  });
                }}
              >
                {t("sourcesPage.deleteMenu")}
              </MenuItem>
            )}
          </Dropdown>
        </div>
      )}
    </div>
  );
}

/** The fields of the source form; config is built from them on save. */
interface FormState {
  name: string;
  host: string;
  port: number;
  security: IMAPConfig["security"];
  username: string;
  password: string;
  skipTLS: boolean;
  mailbox: string;
  read: string;
  move: boolean;
  moveTo: string;
  markRead: boolean;
  deleteNonReports: boolean;
  deleteProcessed: boolean;
  interval: number;
  enabled: boolean;
  manual: string[];
}

function initialForm(kind: Kind, s?: Source): FormState {
  // A new source reads the inbox once a day, marks messages as read and moves reports to Inbox / DMARC / Processed.
  const c = (s?.config ?? {}) as Partial<IMAPConfig> & {
    mailbox?: string;
    label?: string;
  };
  return {
    name: s?.name ?? "",
    host: c.host ?? "",
    port: c.port ?? 993,
    security: c.security ?? "tls",
    username: c.username ?? "",
    password: "",
    skipTLS: !!c.skip_tls_verify,
    mailbox: c.mailbox ?? "",
    read: (kind === "gmail" ? c.label : c.folder) || folderPresets[kind][0],
    move: s ? !!c.move_to : true,
    moveTo: c.move_to || defaultMoveTo[kind],
    markRead: s ? !!c.mark_read : true,
    deleteNonReports: !!c.delete_non_reports,
    deleteProcessed: !!c.delete_processed,
    interval: s?.poll_interval_seconds ?? 86400,
    enabled: s?.enabled ?? true,
    manual: s?.manual_domain_ids ?? [],
  };
}

function configOf(kind: Kind, f: FormState): Record<string, unknown> {
  // Deleting processed messages excludes the other options.
  const after = f.deleteProcessed
    ? { delete_processed: true }
    : {
        mark_read: f.markRead,
        move_to: f.move ? f.moveTo.trim() : "",
        delete_non_reports: f.deleteNonReports,
      };
  if (kind === "imap") {
    return {
      host: f.host.trim(),
      port: Number(f.port),
      security: f.security,
      username: f.username.trim(),
      folder: f.read.trim(),
      skip_tls_verify: f.skipTLS,
      ...after,
    };
  }
  if (kind === "msgraph")
    return { mailbox: f.mailbox.trim(), folder: f.read.trim(), ...after };
  return { label: f.read.trim(), ...after };
}

const kindHints: Record<Kind, MessageKey> = {
  msgraph: msg("sourcesPage.kindHint.msgraph"),
  gmail: msg("sourcesPage.kindHint.gmail"),
  imap: msg("sourcesPage.kindHint.imap"),
};
const providerName: Record<Exclude<Kind, "imap">, string> = {
  msgraph: "Microsoft", // i18n-ignore
  gmail: "Google", // i18n-ignore
};
// The deletion notices, by how each provider deletes a message.
const trashNotice: Record<Kind, MessageKey> = {
  imap: msg("sourcesPage.trash.imap"),
  msgraph: msg("sourcesPage.trash.msgraph"),
  gmail: msg("sourcesPage.trash.gmail"),
};
const nonReportNotice: Record<Kind, MessageKey> = {
  imap: msg("sourcesPage.nonReports.imap"),
  msgraph: msg("sourcesPage.nonReports.msgraph"),
  gmail: msg("sourcesPage.nonReports.gmail"),
};

/**
 * SourceForm adds a source or edits one. IMAP sources are saved and tested; a new Microsoft 365 or Gmail source
 * continues with the provider's sign-in.
 */
function SourceForm({
  kind,
  kinds,
  onKind,
  source,
  onClose,
}: {
  kind: Kind;
  /** For a new source: the kinds to pick from. */
  kinds?: Kind[];
  onKind?: (k: Kind) => void;
  source?: Source;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { orgId, base } = useOrg();
  const qc = useQueryClient();
  const [f, setF] = useState(() => initialForm(kind, source));
  // A new IMAP source is created on the first save; later saves update it.
  const [saved, setSaved] = useState(source);
  const [testError, setTestError] = useState<string>();
  const set = <K extends keyof FormState>(k: K, v: FormState[K]) =>
    setF((x) => ({ ...x, [k]: v }));
  const oauth = kind !== "imap";
  const where = kind === "gmail" ? "label" : "folder";
  // Reading a Microsoft 365 shared mailbox needs an extra permission, granted by signing in again.
  const needsConsent =
    kind === "msgraph" &&
    !!source &&
    !(source as GraphSource).config.mailbox &&
    !!f.mailbox.trim();

  const save = useMutation({
    mutationFn: async (): Promise<{ ok: boolean; error?: string } | null> => {
      const config = configOf(kind, f);
      const common = {
        name: f.name,
        config,
        poll_interval_seconds: f.interval,
      };
      if (oauth && !saved) {
        await startOAuth(base, kind, common);
        return null;
      }
      const body = {
        ...common,
        enabled: f.enabled,
        manual_domain_ids: f.manual,
        ...(kind === "imap" && (f.password || !saved)
          ? { secret: { password: f.password } }
          : {}),
      };
      const s = saved
        ? await api.patch<Source>(`${base}/sources/${saved.id}`, body)
        : await api.post<Source>(`${base}/sources`, { ...body, kind });
      setSaved(s);
      if (needsConsent) {
        await startOAuth(base, kind, { source_id: s.id });
        return null;
      }
      if (!f.enabled) return { ok: true };
      return api.post<{ ok: boolean; error?: string }>(
        `${base}/sources/${s.id}/test`,
      );
    },
    onSuccess: (result) => {
      void qc.invalidateQueries({ queryKey: ["sources", orgId] });
      void qc.invalidateQueries({ queryKey: ["domains", orgId] });
      if (!result) return;
      if (!result.ok) return setTestError(result.error);
      toast.success(source ? t("sourcesPage.saved") : t("sourcesPage.added"));
      onClose();
    },
  });
  const reconnect = useMutation({
    mutationFn: () => startOAuth(base, kind, { source_id: source!.id }),
  });
  const remove = useMutation({
    mutationFn: () => api.delete(`${base}/sources/${source!.id}`),
    onSuccess: () => {
      toast.success(t("sourcesPage.deleted", { name: source!.name }));
      void qc.invalidateQueries({ queryKey: ["sources", orgId] });
      onClose();
    },
  });
  const confirm = useConfirm();
  const submitLabel =
    oauth && (!saved || needsConsent)
      ? t("sourcesPage.continueWith", { provider: providerName[kind] })
      : source
        ? t("sourcesPage.save")
        : t("sourcesPage.add");

  return (
    <Modal
      open
      onClose={onClose}
      closeOnNavigate={false}
      wide="lg"
      title={source ? t("sourcesPage.editName", { name: source.name }) : t("sourcesPage.add")}
      description={
        source
          ? t("sourcesPage.formDescription", { kind: sourceKindLabel(kind), date: fmtDate(source.created_at) })
          : t("sourcesPage.formHelp")
      }
      footer={
        <>
          {source && (
            <Button
              variant="ghost"
              className="mr-auto text-critical-ink"
              loading={remove.isPending}
              onClick={() =>
                confirm({
                  title: t("confirm.title.deleteSource"),
                  message: t("sourcesPage.deleteConfirm", { name: source.name }),
                  confirmLabel: t("confirm.delete"),
                  action: () => remove.mutateAsync(),
                })
              }
            >
              <Trash2 className="size-4" aria-hidden /> {t("sourcesPage.delete")}
            </Button>
          )}
          <Button variant="ghost" onClick={onClose}>
            {testError ? t("common.close") : t("common.cancel")}
          </Button>
          <Button
            variant="primary"
            form="source-form"
            type="submit"
            loading={save.isPending}
          >
            {submitLabel}
          </Button>
        </>
      }
    >
      <form
        id="source-form"
        className="grid gap-x-3 gap-y-4 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          setTestError(undefined);
          save.mutate();
        }}
      >
        {!source && kinds && kinds.length > 1 && (
          <div
            className="grid gap-2 sm:col-span-2 sm:grid-cols-[repeat(auto-fit,minmax(0,1fr))]"
            role="radiogroup"
            aria-label={t("sourcesPage.kind")}
          >
            {kinds.map((k) => (
              <button
                key={k}
                type="button"
                role="radio"
                aria-checked={k === kind}
                onClick={() => onKind?.(k)}
                className={clsx(
                  "flex items-center gap-3 rounded-lg border p-3 text-left sm:flex-col sm:items-start sm:gap-2",
                  k === kind
                    ? "border-accent ring-1 ring-accent"
                    : "border-line hover:border-line-strong",
                )}
              >
                <ProviderIcon kind={k} className="size-8" />
                <span className="min-w-0">
                  <b className="block text-sm font-medium">
                    {sourceKindLabel(k)}
                  </b>
                  <small className="block text-xs text-ink-3">
                    {t(kindHints[k])}
                  </small>
                </span>
              </button>
            ))}
          </div>
        )}
        {source?.last_status === "error" && source.last_error && (
          <div className="flex items-start gap-2 rounded-md bg-critical-soft p-3 text-sm text-critical-ink sm:col-span-2">
            <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span className="min-w-0 break-words">
              {t("sourcesPage.lastErrorResume", { error: source.last_error })}
            </span>
          </div>
        )}
        <div className="sm:col-span-2">
          <Field label={t("domains.name")}>
            <Input
              value={f.name}
              onChange={(e) => set("name", e.target.value)}
              placeholder={t("sourcesPage.namePlaceholder")}
              maxLength={100}
              required
            />
          </Field>
        </div>

        <Section title={t("sourcesPage.connection")} />
        {kind === "imap" ? (
          <>
            <Field label={t("sourcesPage.imapServer")}>
              <Input
                value={f.host}
                onChange={(e) => set("host", e.target.value)}
                placeholder={"imap.example.com"}
                required
              />
            </Field>
            <Field label={t("sourcesPage.portSecurity")}>
              <Select
                className="w-full"
                value={`${f.port}|${f.security}`}
                onChange={(e) => {
                  const [port, security] = e.target.value.split("|");
                  setF((x) => ({
                    ...x,
                    port: Number(port),
                    security: security as IMAPConfig["security"],
                  }));
                }}
              >
                {!["993|tls", "143|starttls", "143|none"].includes(
                  `${f.port}|${f.security}`,
                ) && (
                  <option value={`${f.port}|${f.security}`}>
                    {f.port} · {f.security}
                  </option>
                )}
                <option value="993|tls">{"993 · TLS"}</option>
                <option value="143|starttls">{"143 · STARTTLS"}</option>
                <option value="143|none">{t("sourcesPage.insecure")}</option>
              </Select>
            </Field>
            <Field label={t("sourcesPage.username")}>
              <Input
                value={f.username}
                onChange={(e) => set("username", e.target.value)}
                placeholder={"dmarc@example.com"}
                autoComplete="off"
                required
              />
            </Field>
            <Field
              label={t("sourcesPage.password")}
              hint={saved ? t("sourcesPage.passwordKeep") : t("sourcesPage.passwordGmail")}
            >
              <Input
                type="password"
                value={f.password}
                onChange={(e) => set("password", e.target.value)}
                placeholder={saved ? t("sourcesPage.unchanged") : undefined}
                autoComplete="new-password"
                required={!saved}
              />
            </Field>
            <div className="sm:col-span-2">
              <Option
                on={f.skipTLS}
                onChange={(v) => set("skipTLS", v)}
                title={t("sourcesPage.skipTls")}
                text={t("sourcesPage.skipTlsHelp")}
              />
            </div>
          </>
        ) : source ? (
          <div className="flex flex-wrap items-center gap-3 rounded-xl bg-surface-2 p-3 sm:col-span-2">
            <ProviderIcon kind={kind} className="size-8 bg-surface" />
            <div className="min-w-0 flex-1">
              <b className="block truncate text-sm font-medium">
                {source.account
                  ? t("sourcesPage.connectedAs", { account: source.account })
                  : t("sourcesPage.connected")}
              </b>
              <span className="text-xs text-ink-3">{t("sourcesPage.access")}</span>
            </div>
            <Button
              size="sm"
              onClick={() => reconnect.mutate()}
              loading={reconnect.isPending}
            >
              <RefreshCw className="size-3.5" aria-hidden /> {t("sourcesPage.reconnect")}
            </Button>
          </div>
        ) : (
          <p className="text-sm text-ink-2 sm:col-span-2">
            {t("sourcesPage.signInHelp", { provider: providerName[kind] })}
          </p>
        )}
        {kind === "msgraph" && (
          <div className="sm:col-span-2">
            <Field
              label={t("sourcesPage.sharedMailbox")}
              hint={needsConsent ? t("sourcesPage.sharedConsent") : t("sourcesPage.sharedHelp")}
            >
              <Input
                type="email"
                value={f.mailbox}
                onChange={(e) => set("mailbox", e.target.value)}
                placeholder={"reports@example.com"}
                autoComplete="off"
              />
            </Field>
          </div>
        )}

        <Section title={t("alertsPage.ev.domains")} />
        <div className="sm:col-span-2">
          {oauth && !saved ? (
            <p className="text-sm text-ink-3">{t("sourcesPage.domainsLater")}</p>
          ) : (
            <DomainsField
              source={saved}
              manual={f.manual}
              onChange={(m) => set("manual", m)}
            />
          )}
        </div>

        <Section title={t("sourcesPage.processing")} />
        <Field
          label={kind === "gmail" ? t("sourcesPage.readLabel") : t("sourcesPage.readFolder")}
          hint={kind === "gmail" ? t("sourcesPage.readLabelHelp") : t("sourcesPage.readFolderHelp")}
        >
          <FolderPicker
            kind={kind}
            value={f.read}
            onChange={(v) => set("read", v)}
            label={kind === "gmail" ? t("sourcesPage.label") : t("sourcesPage.folder")}
          />
        </Field>
        <Field
          label={t("sourcesPage.checkEvery")}
          hint={
            source
              ? f.enabled
                ? t("sourcesPage.nextAt", { when: fmtUntil(source.next_poll_at) })
                : t("sourcesPage.nextWhenEnabled")
              : t("sourcesPage.firstCheck")
          }
        >
          <Select
            className="w-full"
            value={f.interval}
            onChange={(e) => set("interval", Number(e.target.value))}
          >
            {!pollIntervals.includes(f.interval) && (
              <option value={f.interval}>{fmtInterval(f.interval)}</option>
            )}
            {pollIntervals.map((s) => (
              <option key={s} value={s}>
                {fmtInterval(s)}
              </option>
            ))}
          </Select>
        </Field>
        <div className="space-y-4 sm:col-span-2">
          <Option
            on={f.deleteProcessed}
            onChange={(v) => set("deleteProcessed", v)}
            title={t("sourcesPage.deleteProcessed")}
            text={t("sourcesPage.deleteProcessedHelp")}
          >
            {f.deleteProcessed && (
              <p className="mt-2 flex items-start gap-2 rounded-md bg-warning-soft p-2.5 text-xs text-warning-ink">
                <TriangleAlert
                  className="mt-px size-3.5 shrink-0"
                  aria-hidden
                />
                <span>{t(trashNotice[kind])}</span>
              </p>
            )}
          </Option>
          <div
            className={clsx(
              "space-y-4",
              f.deleteProcessed && "pointer-events-none opacity-50",
            )}
            aria-disabled={f.deleteProcessed}
          >
            <Option
              on={f.markRead}
              disabled={f.deleteProcessed}
              onChange={(v) => set("markRead", v)}
              title={t("sourcesPage.markRead")}
              text={t("sourcesPage.markReadHelp")}
            />
            <Option
              on={f.move}
              disabled={f.deleteProcessed}
              onChange={(v) => set("move", v)}
              title={where === "label" ? t("sourcesPage.moveLabel") : t("sourcesPage.moveFolder")}
              text={where === "label" ? t("sourcesPage.moveLabelHelp") : t("sourcesPage.moveFolderHelp")}
            >
              {f.move && (
                <div className="mt-2 max-w-80">
                  <FolderPicker
                    kind={kind}
                    value={f.moveTo}
                    onChange={(v) => set("moveTo", v)}
                    label={where === "label" ? t("sourcesPage.moveToLabel") : t("sourcesPage.moveToFolder")}
                  />
                </div>
              )}
            </Option>
            <Option
              on={f.deleteNonReports}
              disabled={f.deleteProcessed}
              onChange={(v) => set("deleteNonReports", v)}
              title={t("sourcesPage.deleteNonReports")}
              text={t(nonReportNotice[kind])}
            />
          </div>
        </div>

        {source && (
          <>
            <Section title={t("topSenders.status")} />
            <div className="sm:col-span-2">
              <Option
                on={f.enabled}
                onChange={(v) => set("enabled", v)}
                title={t("sourcesPage.enabled")}
                text={t("sourcesPage.enabledHelp")}
              />
            </div>
          </>
        )}
        {(save.error || reconnect.error || remove.error) && (
          <div className="sm:col-span-2">
            <ErrorBox error={save.error ?? reconnect.error ?? remove.error} />
          </div>
        )}
        {testError && (
          <div className="sm:col-span-2">
            <ErrorBox
              error={t("sourcesPage.testFailed", { error: testError })}
            />
          </div>
        )}
      </form>
    </Modal>
  );
}

function Section({ title }: { title: string }) {
  return (
    <h3 className="-mb-1 pt-1 text-xs font-medium tracking-wide text-ink-3 uppercase sm:col-span-2">
      {title}
    </h3>
  );
}

/** Option is a switch with a title and an explanation. */
function Option({
  on,
  onChange,
  title,
  text,
  disabled,
  children,
}: {
  on: boolean;
  onChange: (v: boolean) => void;
  title: string;
  text: string;
  disabled?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
      <Switch
        checked={on}
        onCheckedChange={onChange}
        disabled={disabled}
        aria-label={title}
        className="mt-0.5"
      />
      <div>
        <b className="block text-sm font-medium">{title}</b>
        <p className="text-xs text-ink-3">{text}</p>
        {children}
      </div>
    </div>
  );
}

/** FolderPicker chooses a preset folder or label, or a custom path. */
function FolderPicker({
  kind,
  value,
  onChange,
  label,
}: {
  kind: Kind;
  value: string;
  onChange: (v: string) => void;
  label: string;
}) {
  const { t } = useTranslation();
  const presets = folderPresets[kind];
  const [custom, setCustom] = useState(!presets.includes(value));
  return (
    <div className="space-y-2">
      <Select
        className="w-full"
        aria-label={label}
        value={custom ? "" : value}
        onChange={(e) => {
          const v = e.target.value;
          setCustom(!v);
          if (v) onChange(v);
        }}
      >
        {presets.map((p) => (
          <option key={p} value={p}>
            {folderLabel(p)}
          </option>
        ))}
        <option value="">{t("sourcesPage.customPath")}</option>
      </Select>
      {custom && (
        <Input
          aria-label={t("sourcesPage.customPathLabel", { label })}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={"Reports/DMARC"}
          required
        />
      )}
    </div>
  );
}

/** DomainsField shows the domains detected for a source and edits those linked by hand. */
function DomainsField({
  source,
  manual,
  onChange,
}: {
  source?: Source;
  manual: string[];
  onChange: (ids: string[]) => void;
}) {
  const { t } = useTranslation();
  const domains = useDomains();
  const detected =
    source?.domains.filter((l) => l.reasons.some((r) => r !== "manual")) ?? [];
  const detectedIDs = new Set(detected.map((l) => l.domain_id));
  const names = new Map(domains.data?.map((d) => [d.id, d.name]));
  const warnings = new Map(
    source?.domains
      .filter((l) => l.warning)
      .map((l) => [l.domain_id, linkWarning(l)]),
  );
  const available =
    domains.data?.filter(
      (d) => !detectedIDs.has(d.id) && !manual.includes(d.id),
    ) ?? [];
  return (
    <div className="space-y-2">
      <span className="text-sm font-medium">{t("sourcesPage.domainsHere")}</span>
      <div className="flex flex-wrap items-center gap-1.5">
        {detected.map((l) => (
          <span
            key={l.domain_id}
            className="inline-flex h-7 max-w-full items-center gap-1.5 rounded-full bg-surface-2 px-2.5 text-xs"
            title={t("sourcesPage.detected", { reasons: l.reasons.map(linkReason).join(", ") })}
          >
            <Sparkles className="size-3.5 shrink-0 text-ink-3" aria-hidden />
            <span className="truncate">{l.domain_name}</span>
            <small className="text-ink-3">
              {l.reasons
                .filter((r) => r !== "manual")
                .map(linkReason)
                .join(", ")}
            </small>
          </span>
        ))}
        {manual.map((id) => (
          <span
            key={id}
            className="inline-flex h-7 max-w-full items-center gap-1 rounded-full border border-line pr-1 pl-2.5 text-xs"
            title={warnings.get(id)}
          >
            {warnings.get(id) && (
              <TriangleAlert
                className="size-3.5 shrink-0 text-warning-ink"
                aria-label={t("sourcesPage.warning")}
              />
            )}
            <span className="truncate">{names.get(id) ?? id}</span>
            <button
              type="button"
              className="grid size-5 place-items-center rounded-full text-ink-3 hover:bg-surface-2 hover:text-ink"
              aria-label={t("sourcesPage.removeDomain", { domain: names.get(id) ?? id })}
              onClick={() => onChange(manual.filter((x) => x !== id))}
            >
              <X className="size-3.5" aria-hidden />
            </button>
          </span>
        ))}
        {available.length > 0 && (
          <Select
            aria-label={t("sourcesPage.addDomain")}
            className="h-7 w-auto text-xs"
            value=""
            onChange={(e) =>
              e.target.value && onChange([...manual, e.target.value])
            }
          >
            <option value="">{t("sourcesPage.addDomainOption")}</option>
            {available.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </Select>
        )}
      </div>
      <p className="text-xs text-ink-3">{t("sourcesPage.domainsHelp")}</p>
    </div>
  );
}
