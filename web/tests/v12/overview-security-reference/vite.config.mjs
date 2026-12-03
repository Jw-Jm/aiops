import {defineConfig} from "vite";
import react from "@vitejs/plugin-react";
import {fileURLToPath} from "node:url";
export default defineConfig({root:fileURLToPath(new URL(".",import.meta.url)),base:"/__overview_reference/",plugins:[react()],build:{outDir:"/tmp/ops-overview-reference-dist",emptyOutDir:true}});
