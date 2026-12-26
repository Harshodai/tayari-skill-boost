import { describe, expect, it } from "vitest";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const SRC = join(dirname(fileURLToPath(import.meta.url)), "..");

function sourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) {
      if (entry === "node_modules") continue;
      files.push(...sourceFiles(full));
    } else if (/\.(ts|tsx)$/.test(entry)) {
      files.push(full);
    }
  }
  return files;
}

describe("branding: AutoPilot is the single product name (V6)", () => {
  const offenders = sourceFiles(SRC).filter(
    (f) => !/\.test\.(ts|tsx)$/.test(f) && readFileSync(f, "utf8").includes("Apply Assist")
  );

  it("no user-visible 'Apply Assist' remains in src/", () => {
    expect(offenders.map((f) => f.replace(SRC, ""))).toEqual([]);
  });

  it("nav still points AutoPilot at its route", () => {
    const features = readFileSync(join(SRC, "config", "features.ts"), "utf8");
    expect(features).toContain('label: "AutoPilot", href: "/jobs/autopilot"');
  });
});

describe("branding: Jobscout is the single product name (P0)", () => {
  // The old name may survive only inside identifiers, slugs, domains and paths
  // (TayariPet, window.tayariDesktop, X-Tayari-Client-IP, tayari.app).
  const oldName = /(?<![A-Za-z0-9_\-/.@])(Job ?Tayari|Tayari|TAYARI)(?![A-Za-z0-9_])(?!-[a-z])(?!\.[a-z])(?!\/)/;

  const offenders = sourceFiles(SRC).filter(
    (f) => !/\.test\.(ts|tsx)$/.test(f) && oldName.test(readFileSync(f, "utf8"))
  );

  it("no user-visible old name remains in src/", () => {
    expect(offenders.map((f) => f.replace(SRC, ""))).toEqual([]);
  });

  it("index.html title uses Jobscout", () => {
    const html = readFileSync(join(SRC, "..", "index.html"), "utf8");
    expect(html).toContain("<title>Jobscout");
  });
});
