# Build stage
FROM node:26-alpine AS builder

WORKDIR /app

# Copy package files
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./

RUN npm install --global "$(node -p 'require("./package.json").packageManager')" \
    && pnpm install --frozen-lockfile

# Copy source code
COPY index.html tsconfig*.json vite.config.ts vitest.config.ts ./
COPY public ./public
COPY src ./src

# Build the application
RUN pnpm run build

# Production stage
FROM nginx:alpine

# Copy built files to nginx
COPY --from=builder /app/dist /usr/share/nginx/html

# Copy nginx configuration template
COPY nginx.conf.template /etc/nginx/templates/default.conf.template

# Default to the all-in-one Dockery service on the Docker network.
ENV DOCKERY_API_URL=http://dockery:5000 \
    REGISTRY_URL=http://dockery:5000

EXPOSE 80

# nginx will automatically process templates in /etc/nginx/templates/
# and substitute environment variables using envsubst
CMD ["nginx", "-g", "daemon off;"]
