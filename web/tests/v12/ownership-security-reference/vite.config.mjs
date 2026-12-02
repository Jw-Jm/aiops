import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
export default defineConfig({root:fileURLToPath(new URL('.',import.meta.url)),base:'/__ownership_reference/',plugins:[react()],build:{outDir:process.env.OPS_OWNERSHIP_REFERENCE_OUTPUT||'/tmp/ops-ownership-reference-dist',emptyOutDir:true}});
