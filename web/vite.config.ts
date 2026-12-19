import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// base './': the page is served under /apps/<id>/ inside YesNAS, so every address is relative
export default defineConfig({ base: './', plugins: [react(), tailwindcss()] })
