FROM node:22-alpine AS builder

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

# paraglide's vite plugin regenerates src/lib/paraglide from messages/ and
# project.inlang during `vite build`, so no separate i18n codegen step.
COPY . .
RUN npm run build

# Drop devDependencies so the runtime image ships only production deps.
RUN npm prune --omit=dev


FROM node:22-alpine AS runner

WORKDIR /app

COPY --from=builder /app/build ./build
COPY --from=builder /app/package.json ./package.json
COPY --from=builder /app/node_modules ./node_modules

EXPOSE 3000
ENV PORT=3000
ENV HOST=0.0.0.0
ENV NODE_ENV=production

CMD ["node", "build/index.js"]
