import {defineConfig} from "vite";
import react from "@vitejs/plugin-react";
import {fileURLToPath} from "node:url";
export default defineConfig({root:fileURLToPath(new URL(".",import.meta.url)),base:"/__access_reference/",plugins:[react()],build:{outDir:"/tmp/ops-access-security-reference-dist",emptyOutDir:true}});
