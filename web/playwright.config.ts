import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "@playwright/test";

const CHROME_WIN = "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";

function findCachedChromium(): string | undefined {
  const localAppData = process.env.LOCALAPPDATA;
  if (!localAppData) return undefined;
  const cacheDir = path.join(localAppData, "ms-playwright");
  if (!fs.existsSync(cacheDir)) return undefined;
  const dirs = fs
    .readdirSync(cacheDir)
    .filter((d) => /^chromium-\d+$/.test(d))
    .sort()
    .reverse();
  for (const d of dirs) {
    for (const sub of ["chrome-win64", "chrome-win"]) {
      const candidate = path.join(cacheDir, d, sub, "chrome.exe");
      if (fs.existsSync(candidate)) return candidate;
    }
  }
  return undefined;
}

const useChromeChannel = process.platform === "win32" && fs.existsSync(CHROME_WIN);
const cachedExecutable = !useChromeChannel ? findCachedChromium() : undefined;

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  expect: {
    timeout: 10_000,
  },
  reporter: [["list"]],
  use: {
    baseURL: process.env.SKANU_URL || "http://localhost:8080",
    viewport: { width: 1280, height: 800 },
    trace: "on-first-retry",
    screenshot: "only-on-failure",
    ...(useChromeChannel
      ? { channel: "chrome" as const }
      : cachedExecutable
        ? { launchOptions: { executablePath: cachedExecutable } }
        : {}),
  },
});
