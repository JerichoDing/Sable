import { expect, test } from "bun:test";
import { mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { publishBinary } from "../scripts/publish-binary";

test("binary publication never exposes unsigned or failed candidates", async () => {
  const root = await mkdtemp(join(tmpdir(), "pilot-publish-"));
  const destination = join(root, "pi-sidecar");
  try {
    await writeFile(destination, "old-signed");
    await expect(publishBinary(destination, async candidate => {
      await writeFile(candidate, "unsigned");
      expect(await readFile(destination, "utf8")).toBe("old-signed");
      throw new Error("signing failed");
    })).rejects.toThrow("signing failed");
    expect(await readFile(destination, "utf8")).toBe("old-signed");
    expect(await readdir(root)).toEqual(["pi-sidecar"]);
    await publishBinary(destination, async candidate => {
      await writeFile(candidate, "unsigned");
      expect(await readFile(destination, "utf8")).toBe("old-signed");
      await writeFile(candidate, "new-signed");
    });
    expect(await readFile(destination, "utf8")).toBe("new-signed");
    expect(await readdir(root)).toEqual(["pi-sidecar"]);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
