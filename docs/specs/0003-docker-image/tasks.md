# 0003 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova.

- [x] **T1** — ADR 0006 (distribuição da imagem)
  - Requisitos: R3, R10, R13 (pré-requisito)
  - Arquivos: `docs/adr/0006-docker-image-distribution.md`, `docs/adr/README.md`
  - Teste: nenhum novo (docs)
  - Verificar: `just check`

- [x] **T2** — `legarr healthcheck`
  - Requisitos: R6
  - Arquivos: `cmd/legarr/{healthcheck.go,healthcheck_test.go,main.go}`
  - Teste: `healthcheck_test.go::TestHealthcheck` (CA1: 200 → 0; CA2: 500 → 1, porta fechada → 1, servidor parado → 1 dentro do timeout curto), `TestHealthURL` (CA3: `""` → `127.0.0.1:6868`, `:7000` → `127.0.0.1:7000`, `localhost:7000`, `[::1]:7000`, endereço inválido → erro), `TestHealthcheckSubcommand` (despacho por `os.Args` não sobe o servidor)
  - Verificar: `just test ./cmd/legarr -run 'TestHealth'`

- [x] **T3** — Versão no log de subida e log de encerramento
  - Requisitos: R11 (binário), CA8 (log)
  - Arquivos: `cmd/legarr/main.go`
  - Teste: coberto pelo smoke test da T4 (`version=` e `legarr stopped`). Em Go só fica `main_test.go`, que continua passando.
  - Verificar: `just check`; `go build -ldflags "-X main.version=x" ./cmd/legarr && ./legarr` mostra `version=x`

- [x] **T4** — Dockerfile, entrypoint, `.dockerignore` e smoke test
  - Requisitos: R1, R2, R3, R4, R5, R6 (`HEALTHCHECK`), R9, R16
  - Arquivos: `Dockerfile`, `.dockerignore`, `docker/{entrypoint.sh,smoke-test.sh}`, `justfile` (`docker-build`, `docker-smoke`)
  - Teste: `docker/smoke-test.sh` (CA4, CA5, CA6, CA7, CA8, R5, R11); tamanho da imagem `amd64` registrado na nota de desvio
  - Verificar: `just docker-smoke` e `just check` (sem Docker)

- [x] **T5** — Compose de exemplo, README e `.env.example`
  - Requisitos: R7, R15
  - Arquivos: `docker-compose.example.yml`, `docker/compose.smoke.yml`, `docker/smoke-test.sh` (caso CA13), `README.md`, `.env.example`
  - Teste: `docker/smoke-test.sh` (CA13: compose + override sobe, cria `config.yaml`, `media_roots=[/data]` no log)
  - Verificar: `just docker-smoke` e `just check`

- [x] **T6** — Workflow `image.yml`
  - Requisitos: R8, R10, R11 (labels), R12, R13, R14
  - Arquivos: `.github/workflows/image.yml`
  - Teste: o job `test` no PR desta spec (CA9: duas arquiteturas, smoke, sem push); Trivy local contra uma imagem com CVE crítica conhecida → código 1 (CA12), com a saída no PR
  - Verificar: CI verde no PR; `just check`

- [x] **T7** — CHANGELOG e arquitetura
  - Requisitos: — (definição de pronto)
  - Arquivos: `CHANGELOG.md`, `docs/architecture.md`
  - Teste: nenhum novo (docs)
  - Verificar: `just check`

- [ ] **Pós-merge** (não é commit, mas fecha a spec): CA10 (`edge`/`sha-*` e labels com `docker buildx imagetools inspect`; `version=edge` no log), CA11 (`gh attestation verify` e SBOM), e na primeira tag `v0.1.0` as tags `0.1.0`/`0.1`/`latest`. O resultado vai para o PR e o `Status` da spec passa para `implementada`.

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T4: a imagem `amd64` tem 155 MiB descomprimida (`du -sxm /`), ~5 MiB acima do alvo. Quase tudo são as bibliotecas de codec do `ffmpeg` do Alpine (aom, SVT-AV1, libjxl…). O `docker image inspect` mostra 214 MiB porque o image store do containerd soma também os blobs comprimidos, então o smoke test mede com `du`.
- T4: o `.dockerignore` virou allowlist (só `cmd/`, `internal/`, `web/`, `go.mod`, `go.sum` e o entrypoint), com as exclusões do R16 repetidas por segurança. O contexto foi conferido numa cópia com `.env`, `config/`, `bin/`, `node_modules`, `web/dist` e `.git` falsos: nenhum chegou ao build.
- T4: o `HEALTHCHECK` ganhou `--start-interval=2s`, para o container ficar `healthy` em segundos em vez de esperar o primeiro intervalo de 30 s.
- T6: o plano dizia que o workflow de imagem não usaria devbox, mas `.claude/rules/ci.md` exige receitas `just` via `devbox run`. Por decisão do usuário, o smoke test virou a receita `just docker-smoke-test IMAGE VERSION`, chamada pelo CI com `devbox run`; build, scan e push continuam nas actions.
- T6: o plano previa `actions/attest-build-provenance`. Usei `actions/attest`, porque a v4 da primeira virou só um wrapper e o próprio projeto recomenda a segunda para código novo. Sem `predicate`, ela gera a mesma proveniência de build.
- T6: `cancel-in-progress` só em PR, diferente do `ci.yml`, para um push novo em `main` não cancelar uma publicação no meio (imagem enviada sem atestação). O job `publish` também exige `github.repository == 'felipecaninnovaes/legarr'`, para o push na `main` de um fork não tentar publicar.
- T6: o Dependabot ganhou o ecossistema `docker`, para atualizar as imagens base (`node`, `golang`, `alpine`). Sem isso, uma CVE corrigida no Alpine travaria o scan até alguém subir a versão à mão.
- Revisão: o job `test` passou a construir e escanear também a `arm64`, com `load: true` e um segundo Trivy, porque ela também é publicada e o R13 pede o scan antes de publicar. Todas as actions do `image.yml` foram fixadas por SHA de commit, com a versão em comentário, além do que o R14 pede, porque o `publish` pode escrever pacotes e assinar atestações. O gatilho de tag virou `v[0-9]+.[0-9]+.[0-9]+*`, para uma tag fora do padrão não disparar uma publicação que falharia.
