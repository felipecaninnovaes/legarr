# 0003 — Stack: Go + React em binário único, SQLite, distribuído como imagem Docker

- **Status:** aceito
- **Data:** 2026-12-27
- **Decisores:** Felipe Canin Novaes

## Contexto
O legarr é um serviço self-hosted que roda ao lado do Sonarr e do Radarr. Quando um vídeo não tem legenda pt-BR, ele traduz uma legenda que já existe (embutida ou externa) em vez de procurar uma pronta, que é onde o Bazarr falha com animes. O trabalho é quase todo I/O: webhooks e API das *arr, `ffprobe`/`ffmpeg`, parsing de SRT/ASS e chamadas a um provedor de tradução. A interface precisa combinar visualmente com as *arr, que usam React. Quem instala esperando o padrão das *arr espera uma imagem de container com a configuração em `/config`.

## Opções consideradas
1. **Go + React (SPA embutida via `go:embed`)**: stdlib HTTP robusta, binário único, compilação rápida, fácil de chamar processos externos. Contra: dois toolchains no repositório.
2. **Rust (axum) + React**: tipos mais fortes e menos memória. Contra: iteração e compilação mais lentas para um domínio que é quase todo I/O.
3. **Go + templates/htmx**: um toolchain só. Contra: difícil reproduzir o visual e os componentes das *arr.
4. **TypeScript full-stack (Node)**: uma linguagem só. Contra: runtime maior no container e distribuição menos simples que um binário.

## Decisão
Escolhemos **Go no backend (arquitetura hexagonal) e React + TypeScript + Vite no frontend (`web/`)**, com o build do frontend embutido no binário Go. A persistência será **SQLite** em `LEGARR_CONFIG_DIR` e a distribuição será uma **imagem Docker** que já inclui o `ffmpeg`. O motor de tradução fica atrás de uma porta (*port*) plugável; o primeiro adapter fala com APIs compatíveis com OpenAI (Ollama, OpenRouter etc.).

Ferramentas: `go@1.27`, `golangci-lint@2`, `nodejs@26` e `pnpm@11`, fixadas no `devbox.json`. Formatação com gofmt + biome; lint com `go vet` + golangci-lint + biome + `tsc`; testes com `go test` + vitest.

## Consequências
- ✅ Um artefato só para distribuir, com o mesmo modelo mental de deploy das *arr.
- ✅ Núcleo testável sem rede nem ffmpeg; provedores de tradução trocáveis.
- ⚠️ Dois toolchains (Go e Node) no CI e no ambiente local.
- ⚠️ `go:embed` exige que `web/dist` exista: `just setup` cria um placeholder.
- ⚠️ Ainda faltam o Dockerfile, o release automático (release-please) e a escolha do driver SQLite (preferência por um sem CGO). Cada um entra na spec que precisar dele.
