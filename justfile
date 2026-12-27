# Contrato de comandos do projeto.
# Claude Code, hooks, pre-commit e CI chamam SOMENTE estas receitas:
# troque a implementação, nunca o nome.
# Backend Go na raiz; frontend React em web/ (pnpm -C web).

set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

# Lista as receitas
default:
    @just --list --unsorted

# Instala dependências da stack e os git hooks
setup: _web-dist
    pre-commit install --install-hooks --hook-type pre-commit --hook-type commit-msg
    go mod download
    pnpm -C web install --frozen-lockfile

# Verificação completa (exigida pelo hook Stop e pelo CI)
check: fmt-check lint test

# Formata todo o código
fmt:
    gofmt -w cmd internal web/embed.go
    pnpm -C web exec biome format --write .

# Falha se algum arquivo não estiver formatado
fmt-check:
    test -z "$(gofmt -l cmd internal web/embed.go)" || (gofmt -l cmd internal web/embed.go; exit 1)
    pnpm -C web exec biome format .

# Formata um único arquivo (chamado pelo hook PostToolUse a cada edição)
[positional-arguments]
fmt-file file:
    #!/usr/bin/env bash
    set -euo pipefail
    f="$(realpath --relative-to=. "$1")"
    case "$f" in
      *.go) gofmt -w "$f" ;;
      web/*.ts|web/*.tsx|web/*.js|web/*.jsx|web/*.json|web/*.css)
        pnpm -C web exec biome format --write --no-errors-on-unmatched "${f#web/}" ;;
      *) : ;;
    esac

# Lint + typecheck
lint: _web-dist
    go vet ./...
    golangci-lint run
    pnpm -C web exec biome lint .
    pnpm -C web exec tsc --noEmit

# Roda os testes; aceita caminho/filtro: just test internal/httpapi | just test web/src/App.test.tsx
[positional-arguments]
test *args: _web-dist
    #!/usr/bin/env bash
    set -euo pipefail
    if [ $# -eq 0 ]; then
      go test ./...
      pnpm -C web exec vitest run
      exit
    fi
    go_args=(); web_args=()
    # web/... vai para o vitest; arquivo .go ou diretório existente vira pacote Go;
    # o resto (flags como -run X, padrões ./...) passa direto para go test.
    for a in "$@"; do
      p="${a#./}"
      case "$p" in
        web/*) web_args+=("${p#web/}") ;;
        *.go) [ -f "$p" ] && go_args+=("./$(dirname "$p")") || go_args+=("$a") ;;
        *) [ -d "$p" ] && go_args+=("./$p") || go_args+=("$a") ;;
      esac
    done
    if [ ${#web_args[@]} -gt 0 ]; then pnpm -C web exec vitest run "${web_args[@]}"; fi
    if [ ${#go_args[@]} -gt 0 ]; then go test "${go_args[@]}"; fi

# Build de produção: frontend em web/dist, embutido em bin/legarr
build:
    pnpm -C web build
    go build -trimpath -o bin/legarr ./cmd/legarr

# Constrói a imagem Docker local (opcional: o check não depende de Docker)
docker-build:
    docker build --build-arg VERSION=dev -t legarr:dev .

# Constrói a imagem e roda o smoke test (opcional: o check não depende de Docker)
docker-smoke: docker-build (docker-smoke-test "legarr:dev" "dev")

# Smoke test de uma imagem já construída: just docker-smoke-test legarr:dev dev
[positional-arguments]
docker-smoke-test image version="":
    docker/smoke-test.sh "$1" "$2"

# go:embed exige que web/dist exista; cria um placeholder antes do primeiro build
[private]
_web-dist:
    @mkdir -p web/dist && [ -n "$(ls -A web/dist)" ] || echo '<!doctype html><title>legarr</title><p>Rode just build.</p>' > web/dist/index.html

# Procura segredos no histórico git
scan-secrets:
    gitleaks git --redact --no-banner .

# Roda todos os hooks do pre-commit em todos os arquivos
hooks-run:
    pre-commit run --all-files --show-diff-on-failure

# Atualiza as versões dos hooks do pre-commit
hooks-update:
    pre-commit autoupdate
