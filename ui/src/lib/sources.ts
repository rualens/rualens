import { api } from "./api";
import type { OAuthStartInput, OAuthStartResult, Source } from "./types";

export const sourceKindLabels: Record<Source["kind"], string> = {
  imap: "IMAP mailbox",
  msgraph: "Microsoft 365",
  gmail: "Gmail",
};

/**
 * startOAuth asks the API for the provider's authorization URL and leaves the
 * app for it. The provider sends the browser back to the Sources page with
 * oauth_connected or oauth_error in the query string.
 */
export async function startOAuth(
  base: string,
  kind: Source["kind"],
  input: OAuthStartInput,
): Promise<void> {
  const { authorization_url } = await api.post<OAuthStartResult>(
    `${base}/sources/oauth/${kind}`,
    input,
  );
  window.location.assign(authorization_url);
  // Keep callers pending while the browser navigates away.
  await new Promise(() => {});
}

/** Preset folders, or labels for Gmail, as paths separated by /. The first one is read by default. */
export const folderPresets: Record<Source["kind"], string[]> = {
  imap: ["INBOX", "INBOX/DMARC", "INBOX/DMARC/Processed", "Archive"],
  msgraph: ["Inbox", "Inbox/DMARC", "Inbox/DMARC/Processed", "Archive"],
  gmail: ["INBOX", "DMARC", "DMARC/Processed"],
};

/** Where reports are moved by default. */
export const defaultMoveTo: Record<Source["kind"], string> = {
  imap: "INBOX/DMARC/Processed",
  msgraph: "Inbox/DMARC/Processed",
  gmail: "DMARC/Processed",
};

/** folderLabel shows a folder path as Inbox / DMARC. */
export const folderLabel = (path: string) =>
  path
    .split("/")
    .map((p, i) => (i === 0 && p.toUpperCase() === "INBOX" ? "Inbox" : p))
    .join(" / ");

/** How often a source can be checked, in seconds. */
export const pollIntervals = [300, 900, 3600, 21600, 86400];

/** fmtInterval shows an interval in seconds as 15 minutes or 6 hours. */
export function fmtInterval(seconds: number): string {
  const unit = seconds % 3600 === 0 ? ["hour", 3600] : ["minute", 60];
  const n = Math.round(seconds / (unit[1] as number));
  return `${n} ${unit[0]}${n === 1 ? "" : "s"}`;
}

/** fmtUntil shows how long until a time, such as in 6 minutes, or "now" when it is due. */
export function fmtUntil(s: string): string {
  const diff = (new Date(s).getTime() - Date.now()) / 1000;
  if (diff < 60) return "now";
  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
  if (diff < 3600) return rtf.format(Math.round(diff / 60), "minute");
  if (diff < 86400) return rtf.format(Math.round(diff / 3600), "hour");
  return rtf.format(Math.round(diff / 86400), "day");
}

/** sourceStatus sums up how a source is doing, for its card. */
export function sourceStatus(s: Source): {
  tone: "good" | "warning" | "critical" | "info" | "neutral";
  label: string;
} {
  if (!s.enabled) return { tone: "neutral", label: "Paused" };
  if (s.needs_reconnect) return { tone: "warning", label: "Reconnect needed" };
  if (s.running) return { tone: "info", label: "Checking" };
  if (s.last_status === "error") return { tone: "critical", label: "Failing" };
  if (s.last_status === "ok") return { tone: "good", label: "Healthy" };
  return { tone: "neutral", label: "Waiting for the first check" };
}

/** afterImport says what happens to messages once a source has read them. */
export function afterImport(cfg: {
  mark_read?: boolean;
  delete_non_reports?: boolean;
  delete_processed?: boolean;
}): string {
  if (cfg.delete_processed) return "Deleted";
  const what = [
    cfg.mark_read && "Marked as read",
    cfg.delete_non_reports && "other messages deleted",
  ].filter(Boolean);
  return what.length ? what.join(" · ") : "Left as they are";
}
