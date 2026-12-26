import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react-swc";
import path from "path";
import { componentTagger } from "lovable-tagger";
import { mcpPlugin } from "@lovable.dev/mcp-js/stacks/supabase/vite";
import { createHash } from "crypto";

// https://vitejs.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");

  // Without these two values the bundle throws "supabaseUrl is required." and the
  // whole site renders blank. Both are public by design (they ship to every
  // browser and row-level security protects the data), so fall back to them when
  // the build has none. Self-hosted builds keep using their own values.
  if (env.VITE_USE_SELF_HOSTED !== "true") {
    process.env.VITE_SUPABASE_URL ||= env.VITE_SUPABASE_URL || "https://snvhgwconuidoymwdeae.supabase.co";
    process.env.VITE_SUPABASE_PUBLISHABLE_KEY ||=
      env.VITE_SUPABASE_PUBLISHABLE_KEY ||
      "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJzdXBhYmFzZSIsInJlZiI6InNudmhnd2NvbnVpZG95bXdkZWFlIiwicm9sZSI6ImFub24iLCJpYXQiOjE3NjgwMTMxNjgsImV4cCI6MjA4MzU4OTE2OH0.s58gT8TQm1mH9zI8QUIJ4SyuB6H6JcgPK-glskra_V0";
    env.VITE_SUPABASE_URL ||= process.env.VITE_SUPABASE_URL;
    env.VITE_SUPABASE_PUBLISHABLE_KEY ||= process.env.VITE_SUPABASE_PUBLISHABLE_KEY;
  }

  // Fingerprint Supabase env so any change to URL/keys produces a
  // distinct bundle hash — guarantees a fresh build/cache bust.
  const supabaseFingerprint = createHash("sha256")
    .update(
      [
        env.VITE_SUPABASE_URL ?? "",
        env.VITE_SUPABASE_PUBLISHABLE_KEY ?? "",
        env.VITE_SUPABASE_PROJECT_ID ?? "",
      ].join("|")
    )
    .digest("hex")
    .slice(0, 12);

  return {
    base: env.VITE_DESKTOP_BUILD === "true" ? "./" : "/",
    server: {
      host: "::",
      port: 8080,
      proxy: {
        "/api": {
          target: "http://127.0.0.1:8081",
          changeOrigin: true,
        },
        "/healthz": {
          target: "http://127.0.0.1:8081",
          changeOrigin: true,
        },
        "/readyz": {
          target: "http://127.0.0.1:8081",
          changeOrigin: true,
        },
      },
    },
    plugins: [react(), mode === "development" && componentTagger(), mcpPlugin()].filter(Boolean),
    resolve: {
      alias: {
        "@": path.resolve(__dirname, "./src"),
      },
    },
    define: {
      __SUPABASE_FINGERPRINT__: JSON.stringify(supabaseFingerprint),
    },
    build: {
      // Note: do NOT use a naive per-package manualChunks splitter here.
      // Splitting every node_modules folder into its own chunk breaks scoped
      // packages whose subpackages share module-level state (e.g. @sentry/*,
      // @sentry-internal/*, @radix-ui/*) and produces TDZ errors like
      // "Cannot access 'Gt' before initialization" at runtime. Let Rollup
      // handle chunking automatically.
      chunkSizeWarningLimit: 1200,
      cssCodeSplit: true,
      rollupOptions: {
        output: {
          manualChunks(id) {
            if (id.includes("node_modules/@sentry/")) return "sentry";
            if (id.includes("node_modules/@supabase/")) return "supabase";
            if (id.includes("node_modules/recharts/")) return "charts";
            return undefined;
          },
        },
      },
    },
  };
});
