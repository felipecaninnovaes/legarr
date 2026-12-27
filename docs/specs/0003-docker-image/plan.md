# 0003 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
O código Go muda pouco: o subcomando `healthcheck`, a versão no log e um log de encerramento. Todo o resto é empacotamento: `Dockerfile`, entrypoint em shell, `.dockerignore`, compose de exemplo, um script de smoke test e um workflow próprio (`image.yml`). O workflow `ci` não muda, e `just check` continua sem Docker.

**Binário (R6, R11).**
- Em `main()` (`cmd/legarr/main.go:31`), `len(os.Args) > 1 && os.Args[1] == "healthcheck"` desvia para `os.Exit(healthcheck(os.Getenv("LEGARR_ADDR")))` antes de `run()`. Não há parser de flags novo nem dependência nova.
- `healthcheck.go` (novo) define `healthURL(addr string) (string, error)`: vazio vira `:6868`, e `net.SplitHostPort` + host vazio vira `127.0.0.1` (`:7000` → `http://127.0.0.1:7000/api/health`, `[::1]:7000` continua `[::1]`). Também define `healthcheck(addr string) int`, que usa um `http.Client{Timeout: healthTimeout}` (var de 5 s, trocada no teste como `retryDelay`, `main.go:26-29`) e devolve `0` só para `200`. Erro de endereço, de rede ou status diferente → mensagem em `stderr` e `1`. A resposta é fechada com o corpo descartado.
- `var version = "dev"`, sobrescrita por `-ldflags "-X main.version=$VERSION"`. O log `legarr listening` (`main.go:68`) ganha `"version", version`.
- Ao fim de `run()`, depois de `<-workerDone`, entra um `slog.Info("legarr stopped")`, que é o "log de encerramento" do CA8. Hoje a saída limpa não registra nada.

**Imagem (R1, R2, R5, R16).** O `Dockerfile` na raiz tem três estágios:
1. `web`: `FROM --platform=$BUILDPLATFORM node:26-alpine`, `npm i -g pnpm@<11.x exato>`, `pnpm install --frozen-lockfile` com só `package.json` + `pnpm-lock.yaml` copiados (cache de camada) e depois `pnpm build`.
2. `build`: `FROM --platform=$BUILDPLATFORM golang:1.27-alpine`, `go mod download` em camada própria, cópia de `cmd/`, `internal/`, `web/embed.go` e do `web/dist` do estágio 1, e então `CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION"`. O build é cross-compile nativo, sem QEMU para o Go (caso de borda da spec).
3. final: `alpine:3.<atual>` com `apk add --no-cache ffmpeg tzdata su-exec`. O usuário `legarr` é criado com `1000:1000`, sem home nem shell. O `/config` é criado com dono root, para o volume nomeado nascer root e o entrypoint provar que corrige o dono. Seguem `ENV LEGARR_CONFIG_DIR=/config`, `VOLUME /config`, `EXPOSE 6868`, `HEALTHCHECK --interval=30s --timeout=10s --start-period=15s --retries=3 CMD ["legarr","healthcheck"]`, `ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]` e as labels OCI estáticas (`licenses=MIT`, `source`). `version`, `revision` e `created` vêm do `metadata-action` no CI (R11).

`TZ` funciona sem código: o Go lê `TZ` e `/usr/share/zoneinfo`, que vem do `tzdata`. O `.dockerignore` exclui `.git`, `**/node_modules`, `bin/`, `web/dist`, `.env`, `.env.*`, `config/`, `.legarr/` (o diretório do teste manual do README), `.devbox/`, `.direnv/`, `graft/`, `*.db*` e `coverage/`.

**Entrypoint (R3, R4).** `docker/entrypoint.sh`, em `sh` do busybox com `set -eu`:
1. `PUID="${PUID:-1000}"` e o mesmo para `PGID`. Valor vazio usa o padrão. Cada um passa por `case` contra `''|*[!0-9]*`. Se não casar, imprime `legarr: PUID must be a non-negative integer, got "abc"` em stderr e sai com `exit 64` antes de qualquer outra coisa (R4/CA7). `-1` cai no mesmo caso.
2. Se `id -u` não for `0` (container com `user:`, fora de escopo), o script não mexe em nada e faz `exec legarr "$@"`. Não há loop e o erro de permissão do legarr aparece como hoje.
3. Ajusta as linhas `legarr` de `/etc/passwd` e `/etc/group` com `sed` para os IDs pedidos. Isso só serve para o `ps` mostrar o nome, e um GID que já existe em outro grupo do Alpine não quebra nada (caso de borda).
4. `mkdir -p "$LEGARR_CONFIG_DIR"` e `chown -R "$PUID:$PGID"` nele. A mídia não é tocada. Num `/config` somente leitura o `chown` falha e o `set -e` derruba o container com a mensagem do `chown`, sem esconder o erro.
5. `exec su-exec "$PUID:$PGID" legarr "$@"`. Os IDs numéricos dispensam qualquer consulta ao `passwd`. O `su-exec` faz `exec`, sem fork, então o legarr vira o PID 1 e recebe o `SIGTERM` (CA8). `PUID=0` é aceito.

**Compose (R7).** O `docker-compose.example.yml` traz só o serviço `legarr`: `image: ghcr.io/felipecaninnovaes/legarr:latest`, `PUID`/`PGID`/`TZ`, `LEGARR_MEDIA_ROOTS=/data`, `./config:/config`, `/caminho/da/midia:/data`, `6868:6868` e `restart: unless-stopped`. Os comentários mostram `LEGARR_TRANSLATOR_*` e lembram que as instâncias ficam em `instances` no `config.yaml`, com a URL do webhook `http://legarr:6868/...`. O compose não traz outros serviços.

**Smoke test (R9).** `docker/smoke-test.sh IMAGE` usa `bash` e `docker`, sem nenhuma dependência nova. Ele roda no CI e na receita `just docker-smoke`. Cada caso usa um volume nomeado novo, e um `trap` remove containers e volumes:
- CA4: `docker run --rm --entrypoint ffmpeg $IMG -version` e o mesmo com `ffprobe`.
- CA5: sobe sem variáveis e espera até 60 s por `.State.Health.Status == healthy`. Depois confere `wget -qO- 127.0.0.1:6868/api/health` dentro do container (busybox) e `stat -c '%u:%g %a' /config/config.yaml` = `1000:1000 600`.
- CA6: com `PUID=1234 PGID=4321`, confere `grep -E '^(Uid|Gid)' /proc/1/status` (o PID 1 é o legarr) e o dono do `config.yaml`.
- CA7: com `PUID=abc` e depois `PGID=-1`, confere saída diferente de zero e que o log cita a variável.
- CA8: `docker stop` confere `.State.ExitCode == 0` e `legarr stopped` no log.
- R11: o log contém `version=$EXPECTED_VERSION` (argumento opcional do script).
- R5: com `TZ=America/Sao_Paulo`, `date +%z` dentro do container dá `-0300`.
- CA13: `docker compose -f docker-compose.example.yml -f docker/compose.smoke.yml up -d`. O override troca só a imagem e o volume de `/data` por um diretório temporário, e define um `base_url`/`model` falsos para o legarr ficar configurado. O teste espera `media_roots=[/data]` no log `translations enabled` e confere que o `config.yaml` existe.

**Workflow (R8, R10, R12–R14).** O `.github/workflows/image.yml` roda em `push` para `main`, em tags `v*` e em `pull_request`. O padrão é `permissions: contents: read`, e a concorrência segue o `ci.yml`.
- Job `test` (todo evento, sem segredos, roda em fork): checkout, `setup-qemu`, `setup-buildx`, build `linux/amd64` com `load: true`, `VERSION=smoke` e cache `gha`, depois `smoke-test.sh legarr:smoke smoke`. O scan Trivy roda sobre essa imagem com `severity: CRITICAL`, `ignore-unfixed: true` e `exit-code: 1` (R13). Depois, a `linux/arm64` é construída com `load: true` e passa pelo mesmo scan, porque também é publicada (CA9, R13).
- Job `publish` (`needs: test`, `if: github.event_name == 'push'`, nunca em PR): é o único com `packages: write`, `id-token: write` e `attestations: write` (R14). Usa `docker/metadata-action` com `type=edge,branch=main`, `type=sha,prefix=sha-,format=short,enable={{is_default_branch}}`, `type=semver,pattern={{version}}`, `type=semver,pattern={{major}}.{{minor}}` e `flavor: latest=auto`. Com isso, `v1.0.0-rc1` gera só `1.0.0-rc1` e não move `latest` (caso de borda). Depois vem o login no GHCR com `GITHUB_TOKEN` e o `build-push-action` multi-arch a partir do cache do job `test`, com `VERSION=${{ steps.meta.outputs.version }}` (`edge` ou `0.1.0`), as labels do `meta`, `provenance: mode=max` e `sbom: true` (SBOM no registry). Por fim, `actions/attest-build-provenance` com `push-to-registry: true` e o digest, que é o que o `gh attestation verify` confere (CA11). O push do manifesto é um só, com todas as tags, então não há publicação parcial.
- O scan "antes de publicar" é o do job `test`. O `publish` só roda se ele passar, e reconstrói a partir do mesmo cache, o que dá as mesmas camadas.
- Versões: todas as actions ficam fixadas **por SHA de commit**, com a versão em comentário, e o Dependabot as atualiza. A `aquasecurity/trivy-action` já teve tags reescritas num ataque de cadeia de suprimentos, e o job `publish` pode escrever pacotes e assinar atestações. (Mudado na revisão: antes, só o Trivy era fixado por SHA.)
- O job `test` constrói e escaneia `amd64` (com smoke test) e `arm64` (só build e scan), as duas com `load: true`.

**`just` (invariante).** Entram duas receitas novas e opcionais, fora do `check`: `docker-build` (`docker build --build-arg VERSION=dev -t legarr:dev .`) e `docker-smoke` (`docker-build` + `docker/smoke-test.sh legarr:dev dev`). Os nomes existentes não mudam.

Padrões seguidos: vars de pacote trocadas em teste (`main.go:25-29`), testes de `cmd/legarr` com `httptest` (`main_test.go`), workflow com `permissions` explícito e concorrência (`ci.yml`), docs e `.env.example` comentados por variável.

O smoke test roda no CI como `devbox run -- just docker-smoke-test IMAGE VERSION`, como pede `.claude/rules/ci.md`. Build, scan e push são actions da Docker e do Trivy, que não rodam comandos da stack.

## Respostas às questões em aberto da spec
- **Scanner: Trivy.** Lê os pacotes `apk` e os módulos do binário Go (`gobinary`). O `ignore-unfixed` corresponde exatamente a "CVE com correção disponível", e a licença é Apache-2.0. O Grype faria o mesmo, mas a action do Trivy é a mais usada com o `build-push-action` e devolve SARIF se um dia quisermos subir para o code scanning. A action fica fixada por SHA (ver acima).
- **Entrypoint: shell + `su-exec`.** É o modelo das imagens das *arr (o modelo mental que a spec pede), o binário fica igual dentro e fora do Docker, e o `su-exec` (pacote oficial do Alpine, MIT, ~10 KB) faz `exec` sem fork. Um subcomando Go com `setuid` daria teste unitário para a validação, mas colocaria código só de root no binário e mudaria o modelo de execução, que é o gatilho de ADR da spec. A validação do shell é coberta pelo smoke test (CA7).

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| Entrypoint em Go (`legarr entrypoint` com `syscall.Setuid`) | Código privilegiado no binário de produção, que só faria sentido no container; muda o modelo de execução. |
| `gosu` | Binário Go de ~2 MB e não vem empacotado no Alpine; o `su-exec` faz o mesmo. |
| `addgroup`/`adduser` ou `usermod` em runtime | O busybox não tem `usermod`, e `adduser` falha com UID/GID repetido. `sed` mais IDs numéricos no `su-exec` não falha nesses casos. |
| Base `distroless` ou `scratch` | Não tem `ffmpeg` nem shell para o entrypoint; montar o `ffmpeg` estático à mão foge de "repositório oficial do Alpine" (R1). |
| `time/tzdata` embutido no binário | O R5 pede o pacote `tzdata`, que também serve ao `date` e ao `ffmpeg`. |
| `HEALTHCHECK` com `wget`/`curl` | O `curl` não está na imagem, e o `wget` do busybox não diz qual porta usar a partir de `LEGARR_ADDR`. O subcomando lê a mesma variável que o servidor. |
| Smoke test em Go (build tag `docker`) | Teria que pular sem Docker; o script em shell é mais curto e não toca no `just check`. |
| Um job só, com `packages: write` | Viola o R14: PR de fork rodaria com permissão de escrita declarada. |
| Escanear o resultado multi-arch publicado | Aí a imagem já estaria publicada; a spec pede o scan antes. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `docs/adr/0006-*.md`, `docs/adr/README.md` | modelo da imagem: GHCR + tags, entrypoint shell/`su-exec`, Trivy | R3, R10, R13 |
| `cmd/legarr/healthcheck.go` (novo), `main.go` | subcomando `healthcheck`, `version`, log `legarr stopped` | R6, R11, CA8 |
| `Dockerfile`, `.dockerignore` (novos) | build multi-stage e imagem final | R1, R2, R5, R6, R16 |
| `docker/entrypoint.sh` (novo) | `PUID`/`PGID`, `/config`, `su-exec` | R3, R4 |
| `docker/smoke-test.sh`, `docker/compose.smoke.yml` (novos) | smoke test | R9, CA4–CA8, CA13 |
| `justfile` | receitas `docker-build` e `docker-smoke` | invariante |
| `docker-compose.example.yml` (novo) | compose de exemplo | R7 |
| `.github/workflows/image.yml` (novo) | build, smoke, scan, publicação, atestação | R8, R10–R14 |
| `README.md`, `.env.example` | instalação com Docker; `PUID`, `PGID`, `TZ` | R15 |
| `CHANGELOG.md`, `docs/architecture.md` | imagem publicada; seção de distribuição/deploy | — |

## Contratos alterados
Tudo aditivo:
- **CLI:** novo `legarr healthcheck` (saída `0`/`1`). `legarr` sem argumentos continua igual.
- **Log:** `legarr listening` ganha o campo `version`, e entra o novo `legarr stopped`.
- **Público novo:** a imagem `ghcr.io/felipecaninnovaes/legarr`, com tags `edge`, `sha-<7>`, `X.Y.Z`, `X.Y` e `latest`, e as variáveis `PUID`, `PGID` e `TZ`, lidas só pelo entrypoint e não pelo legarr. O nome da imagem e o esquema de tags viram contrato quando alguém fizer pull, por isso entram no ADR 0006.
- O `config.yaml` e as `LEGARR_*` não mudam (invariante).

## Estratégia de teste
| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R6 / CA1, CA2 | unitário com `httptest` (200 → 0; 500 → 1; porta fechada → 1; servidor que não responde → 1 em ≈ `healthTimeout` curto) | `cmd/legarr/healthcheck_test.go::TestHealthcheck` |
| R6 / CA3 | unitário (tabela: `""`, `:7000`, `localhost:7000`, `[::1]:7000`, `0.0.0.0:7000`, `inválido`) | `healthcheck_test.go::TestHealthURL` |
| R6 (despacho) | o subcomando não sobe o servidor | `healthcheck_test.go::TestHealthcheckSubcommand` (`os.Args` trocado; sai sem escutar) |
| R1, R2 / CA4 | smoke (ffmpeg, ffprobe) | `docker/smoke-test.sh` |
| R2, R3, R6 / CA5 | smoke (healthy, `/api/health`, dono e modo do `config.yaml`) | `docker/smoke-test.sh` |
| R3 / CA6 | smoke (`/proc/1/status`, dono) | `docker/smoke-test.sh` |
| R4 / CA7 | smoke (`PUID=abc`, `PGID=-1`) | `docker/smoke-test.sh` |
| R3 / CA8 | smoke (`docker stop` → código 0 + `legarr stopped`) | `docker/smoke-test.sh` |
| R5 | smoke (`TZ` → `date +%z`) | `docker/smoke-test.sh` |
| R11 (versão) | smoke (`version=<arg>` no log) | `docker/smoke-test.sh` |
| R7, R15 / CA13 | smoke com compose + override | `docker/smoke-test.sh`, `docker/compose.smoke.yml` |
| R8 / CA9 | CI no PR desta spec (build das duas arquiteturas, smoke, nenhum push) | `image.yml`, job `test` |
| R10, R11 / CA10 | conferência após o merge (`edge`, `sha-*`, labels via `docker buildx imagetools inspect`) e na primeira tag `v0.1.0` | manual, registrado no PR |
| R12 / CA11 | `gh attestation verify oci://ghcr.io/felipecaninnovaes/legarr:edge --owner felipecaninnovaes` e `imagetools inspect --format '{{json .SBOM}}'` | manual, após o merge |
| R13 / CA12 | Trivy local com os mesmos parâmetros contra uma imagem com CVE crítica conhecida (ex.: `alpine:3.12`), que deve sair com código 1 | manual, registrado no PR |
| R14 | revisão do YAML (`permissions` por job, versões fixadas) | `/review` (security-reviewer) |
| R16 | manual: com um `.env` e um `config/` falsos na raiz, `docker build --progress=plain` mostra o contexto pequeno (sem `.git`/`node_modules`), e o build não os copia | registrado no PR (T4) |

## Riscos e mitigação
- **Tamanho acima de ~150 MB.** O `ffmpeg` do Alpine puxa muitas bibliotecas de codec. O tamanho é medido na T3. Se passar, a primeira opção é trocar `ffmpeg` por `ffmpeg` sem `-doc` e conferir os `apk` extras. Se ainda não bastar, o tamanho real fica registrado no PR e na spec, porque a spec diz "alvo", não limite.
- **Build de `arm64` lento.** Só o `apk add` do estágio final roda em QEMU. O cache `gha` cobre os builds seguintes.
- **A imagem publicada não ser byte a byte a escaneada.** Ela é reconstruída do mesmo cache e do mesmo commit no job seguinte. Se o cache expirar entre os jobs, o `apk` pode trazer um pacote mais novo, que é aceitável (mais novo, não mais vulnerável).
- **Trivy falhar por CVE nova sem relação com o PR.** Isso é o que a spec pede (CA12). A correção costuma ser um rebuild com o `apk` atualizado. Para um falso positivo, existe `.trivyignore` com justificativa, mas ele não é criado agora.
- **Comprometimento de action de terceiros.** O Trivy fica fixado por SHA, e as actions que publicam são todas `docker/*` e `actions/*`.
- **`chown -R` lento num `/config` grande.** Hoje ele só tem o `config.yaml`. Quando entrar o SQLite, o custo continua pequeno.

## Rollback
Reverter o PR remove o workflow, e nada mais é publicado. As tags já publicadas ficam no GHCR e podem ser apagadas na página do pacote. Se uma versão publicada tiver problema, a correção é publicar uma tag nova, e `latest` passa a apontar para ela. Também dá para mover `latest` à mão com `docker buildx imagetools create -t ...:latest ...:<versão boa>`. O código Go é aditivo, e reverter só o `healthcheck` exige tirar o `HEALTHCHECK` do Dockerfile.

## Decisões que viram ADR
- → ADR 0006: distribuição da imagem. Registry GHCR, nome `ghcr.io/felipecaninnovaes/legarr`, esquema de tags (`edge`, `sha-*`, semver, `latest` só em release estável), modelo root + entrypoint shell com `su-exec` e `PUID`/`PGID`, e Trivy com bloqueio em CVE crítica corrigível. Estende o ADR 0003, que deixou o Dockerfile pendente.
