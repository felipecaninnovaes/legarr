# legarr

Legendas **pt-BR** para a sua biblioteca do **Sonarr** e do **Radarr**, mesmo quando ninguém publicou uma.

Muitos lançamentos, principalmente de anime, não têm legenda em português, e ferramentas como o [Bazarr](https://github.com/morpheus65535/bazarr) não encontram nada para baixar. O legarr verifica se o vídeo já tem legenda pt-BR. Se não tiver, ele **traduz uma legenda que o arquivo já tem** (por exemplo, a faixa em inglês embutida no MKV) com um provedor de tradução plugável, que pode ser um LLM local via Ollama ou qualquer API compatível com OpenAI. A interface web segue o visual das *arr.

> **Status:** em desenvolvimento inicial. Já existe o núcleo de tradução por arquivo, disparado pela API HTTP. A integração com Sonarr/Radarr e a UI ainda não existem.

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

Requer `ffmpeg`/`ffprobe` no `PATH` (o `devbox shell` já inclui).

## Configuração

Na primeira subida, o legarr cria `$LEGARR_CONFIG_DIR/config.yaml` (padrão `/config`) com os valores padrão comentados e permissão `0600`. Enquanto faltarem `translator.base_url`, `translator.model` ou `media_roots`, ele sobe em modo "não configurado", e `POST /api/translations` responde `503` com a lista do que falta. Edite o arquivo e reinicie. Toda chave tem uma variável de ambiente equivalente, que tem precedência sobre o arquivo: veja [.env.example](.env.example) e o [ADR 0004](docs/adr/0004-config-file-yaml.md).

## Traduzindo um vídeo

```bash
curl -s -X POST localhost:6868/api/translations \
  -H 'Content-Type: application/json' \
  -d '{"path": "/tv/Show/Season 01/Show S01E01.mkv"}'
# → 202 {"id": "3f9c…", "status": "queued", ...}

curl -s localhost:6868/api/translations/3f9c…
# → {"status": "done", "output": "/tv/Show/Season 01/Show S01E01.pt-BR.srt", "source": {"language": "eng", "kind": "embedded", "track": 2}, ...}
```

O caminho precisa estar dentro de `media_roots`. Os jobs terminam como `done`, `skipped` (por exemplo, `already_has_portuguese`, `no_source` ou `output_exists`) ou `failed`, e o campo `reason` traz o motivo. O legarr nunca altera o vídeo nem legendas existentes: ele só cria `<vídeo>.pt-BR.srt|ass`. A fila fica em memória e se perde ao reiniciar.

### Teste manual com Ollama

Os testes automáticos nunca chamam um LLM real. Para testar de ponta a ponta:

```bash
ollama pull qwen3:8b            # ou outro modelo
export LEGARR_CONFIG_DIR=$PWD/.legarr LEGARR_MEDIA_ROOTS=$HOME/Videos
export LEGARR_TRANSLATOR_BASE_URL=http://localhost:11434/v1 LEGARR_TRANSLATOR_MODEL=qwen3:8b
go run ./cmd/legarr
# em outro terminal: o POST acima com um vídeo em ~/Videos que tenha legenda em inglês
```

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
