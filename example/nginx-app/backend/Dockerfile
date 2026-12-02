FROM mirror.houlang.cloud/dh/node:22-alpine
WORKDIR /app
ENV NODE_ENV=production
COPY package.json package-lock.json* ./
RUN npm install --omit=dev --no-audit --no-fund
COPY src ./src
EXPOSE 3001
USER node
CMD ["node", "src/server.js"]
