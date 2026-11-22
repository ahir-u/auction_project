FROM node:24.22.3-trixie-slim

WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci

COPY index.html vite.config.js .oxlintrc.json .gitignore ./
COPY public/ ./public/
COPY src/ ./src/

CMD ["npm", "run", "dev", "--", "--host", "0.0.0.0", "--port", "5173", "--strictPort"]
