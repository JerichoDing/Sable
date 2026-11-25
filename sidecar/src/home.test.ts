import { expect, test } from "bun:test";
import { pilotHome } from "./home";

test("persistent paths require an absolute home even if cwd is writable", () => {
  const key = process.platform === "win32" ? "USERPROFILE" : "HOME";
  const original = process.env[key];
  try {
    delete process.env[key];
    expect(pilotHome).toThrow("absolute home");
    process.env[key] = "undefined";
    expect(pilotHome).toThrow("absolute home");
  } finally {
    if (original === undefined) delete process.env[key];
    else process.env[key] = original;
  }
});
