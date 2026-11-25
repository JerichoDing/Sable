import { mkdir, mkdtemp, rename, rm } from "node:fs/promises";
import { basename, dirname, join } from "node:path";

// Keep the published executable intact while compiling/signing. A same-volume
// rename leaves existing processes on their old inode and new launches on the
// fully prepared binary. Each concurrent build owns a separate staging folder.
export async function publishBinary(
  destination: string,
  prepare: (candidate: string) => Promise<void>,
): Promise<void> {
  const parent = dirname(destination);
  await mkdir(parent, { recursive: true });
  const staging = await mkdtemp(join(parent, ".sidecar-build-"));
  try {
    const candidate = join(staging, basename(destination));
    await prepare(candidate);
    await rename(candidate, destination);
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
}
