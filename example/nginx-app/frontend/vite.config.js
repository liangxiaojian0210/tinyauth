import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// 本地开发时：npm run dev 启动 5173，/api 请求代理到后端 3001
// 生产环境由 nginx 完成同样的路径转发
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:3001',
        changeOrigin: true,
      },
    },
  },
});
