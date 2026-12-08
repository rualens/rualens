import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("server-only", () => ({}));
vi.mock("./logger", () => ({ logger: { warn: vi.fn(), info: vi.fn(), error: vi.fn(), debug: vi.fn() } }));

async function load(registration: string | undefined, ok = true) {
  vi.resetModules();
  vi.stubEnv("RUALENS_API_URL", "http://api:8000/");
  const fetchMock = vi.fn(async () => ({ ok, json: async () => ({ features: { registration } }) }));
  vi.stubGlobal("fetch", fetchMock);
  return { mod: await import("./rualens"), fetchMock };
}

describe("rualens", () => {
  beforeEach(() => vi.useRealTimers());
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  test("closed sign-up turns allowRegister off", async () => {
    const { mod, fetchMock } = await load("closed");
    const out = await mod.withRegistration({ allowRegister: true } as never);
    expect(out?.allowRegister).toBe(false);
    expect(fetchMock).toHaveBeenCalledWith("http://api:8000/api/v1/config", expect.anything());
  });

  test("open and invited sign-up keep the settings", async () => {
    for (const mode of ["open", "invited"]) {
      const { mod } = await load(mode);
      expect((await mod.withRegistration({ allowRegister: true } as never))?.allowRegister).toBe(true);
      expect(await mod.registrationMode()).toBe(mode);
    }
  });

  test("an unreachable API changes nothing", async () => {
    const { mod } = await load("closed", false);
    expect(await mod.registrationMode()).toBeUndefined();
    expect((await mod.withRegistration({ allowRegister: true } as never))?.allowRegister).toBe(true);
  });

  test("the mode is cached", async () => {
    const { mod, fetchMock } = await load("invited");
    await mod.registrationMode();
    await mod.registrationMode();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  test("refusals are the failed action executions", async () => {
    const { mod } = await load("open");
    expect(mod.isSignUpRefused(new Error("[failed_precondition] Execution failed (EXEC-dra6yamk98)"))).toBe(true);
    expect(mod.isSignUpRefused(new Error("[already_exists] User already exists"))).toBe(false);
  });
});
