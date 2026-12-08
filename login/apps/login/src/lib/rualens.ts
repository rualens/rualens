import "server-only";

import { LoginSettings } from "@zitadel/proto/zitadel/settings/v2/login_settings_pb";

import { logger } from "./logger";

/** Who may sign up, as the registration instance setting of RuaLens says. */
export type RegistrationMode = "open" | "invited" | "closed";

const ttl = 30_000;
let cached: { mode: RegistrationMode | undefined; at: number } | undefined;

/**
 * registrationMode reads who may sign up from the configuration of the RuaLens API at RUALENS_API_URL, for 30
 * seconds. It is undefined without the variable or when the API does not answer: Zitadel still refuses the sign-ups
 * RuaLens does not allow, through its sign-up check action.
 */
export async function registrationMode(): Promise<RegistrationMode | undefined> {
  const base = process.env.RUALENS_API_URL;
  if (!base) {
    return undefined;
  }
  if (cached && Date.now() - cached.at < ttl) {
    return cached.mode;
  }
  let mode: RegistrationMode | undefined;
  try {
    const res = await fetch(`${base.replace(/\/+$/, "")}/api/v1/config`, {
      cache: "no-store",
      signal: AbortSignal.timeout(2_000),
    });
    if (res.ok) {
      const body = (await res.json()) as { features?: { registration?: string } };
      const value = body.features?.registration;
      if (value === "open" || value === "invited" || value === "closed") {
        mode = value;
      }
    }
  } catch (error) {
    logger.warn("Could not read the registration mode from RuaLens", { error });
  }
  cached = { mode, at: Date.now() };
  return mode;
}

/** withRegistration turns sign-up off in the login settings when RuaLens closes it. */
export async function withRegistration(settings: LoginSettings | undefined): Promise<LoginSettings | undefined> {
  if (!settings || !settings.allowRegister || (await registrationMode()) !== "closed") {
    return settings;
  }
  return { ...settings, allowRegister: false };
}

/**
 * isSignUpRefused tells whether a user creation failed because the sign-up check of RuaLens refused it: Zitadel
 * reports a failed action execution, whose ID starts with EXEC-.
 */
export function isSignUpRefused(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error);
  return /EXEC-[A-Za-z0-9]+/.test(message) || /execution failed/i.test(message);
}
