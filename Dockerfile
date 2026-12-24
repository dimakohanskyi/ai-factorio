# factory web in a container: a viewer over a store you mount at /work/dwizard-store.
# The store's factory.yaml points at ../dwizard-factory/skillsets, so the image keeps that layout.
# Actions (approve, resume, start …) spawn `factory <verb>`, which needs sbx, gh and the agent CLIs:
# those are not in the image, so run actions from the host binary (see docs/guide.md, "Web page in Docker").

FROM node:24-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS bin
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /factory ./cmd/factory

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /work/dwizard-factory
COPY --from=bin /factory ./factory
COPY pipeline.yaml ./
COPY skillsets ./skillsets
EXPOSE 7070
ENTRYPOINT ["/work/dwizard-factory/factory"]
CMD ["web", "--addr", "0.0.0.0:7070", "--store", "/work/dwizard-store", "--pipeline", "/work/dwizard-factory/pipeline.yaml"]
