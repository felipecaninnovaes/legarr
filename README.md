# legarr

Legendas **pt-BR** para a sua biblioteca do **Sonarr** e do **Radarr**, mesmo quando ninguém publicou uma.

Muitos lançamentos, principalmente de anime, não têm legenda em português, e ferramentas como o [Bazarr](https://github.com/morpheus65535/bazarr) não encontram nada para baixar. O legarr verifica se o vídeo já tem legenda pt-BR. Se não tiver, ele **traduz uma legenda que o arquivo já tem** (por exemplo, a faixa em inglês embutida no MKV) com um provedor de tradução plugável, que pode ser um LLM local via Ollama ou qualquer API compatível com OpenAI. A interface web segue o visual das *arr.

> **Status:** em desenvolvimento inicial. Por enquanto existe só o esqueleto (servidor HTTP, `/api/health` e a UI vazia).

## Rodando localmente

Requer [devbox](https://www.jetify.com/devbox) (Go, Node, pnpm e as demais ferramentas são fixadas em `devbox.json`).

```bash
devbox shell        # ou: direnv allow
just setup          # dependências e git hooks
just build          # gera bin/legarr com a UI embutida
./bin/legarr        # http://localhost:6868
```

Desenvolvimento com hot reload:

```bash
go run ./cmd/legarr     # API na porta 6868
pnpm -C web dev         # UI no Vite, com proxy de /api para a 6868
```

Configuração por variáveis de ambiente: veja [.env.example](.env.example).

## Contribuindo

| Comando | Faz |
|---|---|
| `just check` | fmt-check + lint + testes (o mesmo que o CI roda) |
| `just test <alvo>` | um pacote Go (`internal/httpapi`), um teste (`./internal/httpapi -run TestHealth`) ou um arquivo web (`web/src/App.test.tsx`) |
| `just fmt` | formata Go (gofmt) e web (biome) |

- Branches curtas a partir de `main` (`feat/`, `fix/`, …), PR com squash merge e [Conventional Commits](https://www.conventionalcommits.org/pt-br/).
- Toda mudança de comportamento vem com teste.
- Arquitetura: [docs/architecture.md](docs/architecture.md) · Decisões: [docs/adr/](docs/adr/) · Segurança: [SECURITY.md](SECURITY.md).

## Desenvolvimento com IA

Este repositório foi criado a partir de um modelo para desenvolvimento com **Claude Code**: contexto em [CLAUDE.md](CLAUDE.md), fluxo spec-driven (`/spec` → `/plan` → `/implement` → `/review` → `/ship`), hooks que bloqueiam segredos e commits na `main` e um contrato único de comandos via `just`. Detalhes em [docs/workflow.md](docs/workflow.md); os princípios estão em [docs/ai-guidelines.md](docs/ai-guidelines.md).

## Licença
[MIT](LICENSE) © Felipe Canin Novaes
