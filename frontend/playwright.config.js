import { defineConfig, devices } from "@playwright/test";

// WebKit runs only the attachments specs: Commander ships in WKWebView on
// macOS, and paste/drop event shapes are where the engines differ. Set
// PW_SKIP_WEBKIT=1 on a machine where `npx playwright install webkit` fails.
const projects = [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }];
if (!process.env.PW_SKIP_WEBKIT) {
  projects.push({ name: "webkit", testMatch: /(attachments|doc-jump)\.spec\.js/, use: { ...devices["Desktop Safari"] } });
}

// PW_PORT lets a run coexist with another project's preview server on 4173.
const port = process.env.PW_PORT || "4173";

export default defineConfig({
  testDir: "./tests",
  webServer: {
    command: `npm run build && npx vite preview --port ${port} --strictPort`,
    url: `http://localhost:${port}`,
    reuseExistingServer: false,
    timeout: 120000,
  },
  use: {
    baseURL: `http://localhost:${port}`,
    contextOptions: { reducedMotion: "reduce" },
  },
  projects,
});
