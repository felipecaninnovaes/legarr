# 0003 — Imagem Docker publicada no GHCR

- **Status:** implementada <!-- rascunho | aprovada | implementada | abandonada -->
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-27
- **ADRs relacionados:** [0003](../../adr/0003-go-react-single-binary-stack.md), [0004](../../adr/0004-config-file-yaml.md)

## Contexto e problema
O legarr já traduz legendas sob demanda e pelo webhook do Sonarr/Radarr (specs 0001 e 0002), mas não há forma pronta de instalá-lo. Quem roda Sonarr e Radarr usa quase sempre Docker, com imagens que seguem um padrão conhecido: configuração em `/config`, `PUID`/`PGID` para escolher o dono dos arquivos, `TZ` e uma tag `latest`. Hoje essa pessoa precisaria compilar o binário (Go + Node) e instalar o `ffmpeg` à mão. O [ADR 0003](../../adr/0003-go-react-single-binary-stack.md) já decidiu que a distribuição é uma imagem Docker com `ffmpeg` e deixou o Dockerfile pendente.

## Objetivos
- Instalar o legarr com um `docker compose up`, no mesmo modelo mental das imagens das *arr.
- Legendas gravadas com o dono que a pessoa escolheu (`PUID`/`PGID`), para que Sonarr, Radarr e o player as leiam e removam sem erro de permissão.
- Imagem publicada automaticamente no GHCR, verificada em todo PR e com proveniência rastreável.

## Fora de escopo
- Release automático (release-please, notas de versão, GitHub Releases). A tag `vX.Y.Z` é criada à mão.
- Publicar em Docker Hub ou outros registries além do GHCR.
- Arquiteturas além de `linux/amd64` e `linux/arm64` (armv7, Windows).
- Aceleração por GPU, Ollama ou qualquer outro serviço dentro da imagem ou do compose de exemplo.
- Rodar como não-root desde o início via `user:` do Docker (o entrypoint pode aceitar isso no futuro).
- Mudar o dono ou as permissões dos arquivos de mídia: o entrypoint só ajusta `/config`.
- Helm chart, pacotes de distribuição (deb/rpm), Unraid/TrueNAS templates.
- Mudanças no formato do `config.yaml` ou novas variáveis `LEGARR_*` de configuração.

## Requisitos
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | Um `Dockerfile` multi-stage na raiz constrói o frontend (Node/pnpm) e o binário Go (`CGO_ENABLED=0`, `-trimpath`) e produz uma imagem final baseada em Alpine com `ffmpeg` e `ffprobe` do repositório oficial do Alpine. Toolchains de build não vão para a imagem final. | obrigatório |
| R2 | A imagem final expõe a porta `6868`, declara `VOLUME /config`, define `LEGARR_CONFIG_DIR=/config` e não declara volume de mídia. | obrigatório |
| R3 | O container sobe como root e um entrypoint ajusta o usuário `legarr` para `PUID`/`PGID` (padrão `1000`/`1000`), garante que `/config` exista e pertença a esse usuário, e então executa o legarr **como esse usuário** (sem root) com `exec`, para que o legarr seja o PID 1 lógico e receba `SIGTERM`. | obrigatório |
| R4 | `PUID` ou `PGID` que não sejam inteiros não negativos fazem o container encerrar com código diferente de zero e uma mensagem que cita a variável, sem iniciar o legarr. | obrigatório |
| R5 | A variável `TZ` define o fuso dos logs (pacote `tzdata` na imagem). | obrigatório |
| R6 | O binário ganha o subcomando `legarr healthcheck`, que faz `GET /api/health` no endereço de `LEGARR_ADDR` (padrão `:6868`; host vazio vira `127.0.0.1`), com timeout de 5 s, e sai com `0` se a resposta for `200` e `1` caso contrário. O Dockerfile usa esse subcomando no `HEALTHCHECK`. | obrigatório |
| R7 | O repositório traz um `docker-compose.example.yml` com só o serviço legarr: imagem do GHCR, `PUID`, `PGID`, `TZ`, `/config` em volume, a mídia montada em `/data` (mesmo caminho do Sonarr/Radarr) com `LEGARR_MEDIA_ROOTS=/data`, a porta `6868` e comentários mostrando como apontar para Sonarr, Radarr e um provedor de tradução existentes. | obrigatório |
| R8 | Um workflow do GitHub Actions constrói a imagem para `linux/amd64` e `linux/arm64`. Em PR, constrói sem publicar e roda o smoke test (R9). | obrigatório |
| R9 | O smoke test sobe o container construído e verifica: `GET /api/health` responde `200`; o status de saúde do Docker chega a `healthy`; `ffmpeg -version` e `ffprobe -version` funcionam dentro do container; com `PUID`/`PGID` diferentes de 1000, o processo do legarr roda com esse UID/GID e o `config.yaml` criado pertence a eles; com `PUID=abc`, o container sai com código diferente de zero. | obrigatório |
| R10 | Push em `main` publica `ghcr.io/felipecaninnovaes/legarr` com as tags `edge` e `sha-<7 caracteres>`. Uma tag git `vX.Y.Z` publica `X.Y.Z`, `X.Y` e `latest`. Nada é publicado a partir de PR, inclusive de forks. | obrigatório |
| R11 | A imagem publicada leva labels OCI (`org.opencontainers.image.source`, `version`, `revision`, `licenses=MIT`, `created`), e o binário informa a versão (`X.Y.Z`, `edge` ou `dev` fora do CI) no log de subida. | obrigatório |
| R12 | Cada imagem publicada tem atestação de proveniência de build e SBOM publicados no GHCR junto da imagem. | obrigatório |
| R13 | O CI escaneia a imagem por vulnerabilidades e falha em CVE de severidade crítica que tenha correção disponível, tanto em PR quanto antes de publicar. | obrigatório |
| R14 | O workflow de imagem usa as permissões mínimas: `contents: read` por padrão; `packages: write`, `id-token: write` e `attestations: write` só no job que publica. Actions de terceiros fixadas por versão. | obrigatório |
| R15 | O README ganha a seção de instalação com Docker (compose, `PUID`/`PGID`, por que montar a mídia no mesmo caminho das *arr) e o `.env.example` documenta `PUID`, `PGID` e `TZ`. | obrigatório |
| R16 | Um arquivo `.dockerignore` mantém fora do contexto de build `.git`, `node_modules`, `bin/`, `web/dist`, `.env` e arquivos de configuração locais. | obrigatório |

## Critérios de aceite
Cada critério vira pelo menos um teste (Go para o subcomando; smoke test do CI para a imagem).

- **CA1 (R6)** — Dado um servidor que responde `200` em `/api/health` no endereço de `LEGARR_ADDR`, quando `legarr healthcheck` roda, então sai com `0`.
- **CA2 (R6)** — Dado um servidor que responde `500`, ou nenhum servidor escutando, quando `legarr healthcheck` roda, então sai com `1` sem travar além do timeout.
- **CA3 (R6)** — Dado `LEGARR_ADDR=:7000` (host vazio), quando `legarr healthcheck` roda, então consulta `http://127.0.0.1:7000/api/health`; dado `LEGARR_ADDR` ausente, consulta a porta `6868`.
- **CA4 (R1, R9)** — Dado a imagem construída, quando se roda `ffmpeg -version` e `ffprobe -version` dentro dela, então os dois saem com `0`.
- **CA5 (R2, R3, R6, R9)** — Dado o container iniciado sem variáveis, quando ele termina de subir, então `GET /api/health` responde `200`, o status do Docker vira `healthy` e o `config.yaml` é criado em `/config` com dono `1000:1000` e permissão `0600`.
- **CA6 (R3, R9)** — Dado `PUID=1234` e `PGID=4321` e um `/config` vazio pertencente a root, quando o container sobe, então o processo `legarr` roda com UID `1234` e GID `4321` e o `config.yaml` pertence a `1234:4321`.
- **CA7 (R4, R9)** — Dado `PUID=abc` (ou `PGID=-1`), quando o container sobe, então ele sai com código diferente de zero e o log cita a variável inválida.
- **CA8 (R3)** — Dado o container em execução, quando recebe `docker stop`, então o legarr encerra de forma limpa (log de encerramento, código `0`) antes do timeout do Docker.
- **CA9 (R8, R10)** — Dado um PR, quando o workflow roda, então a imagem é construída para as duas arquiteturas, o smoke test passa e nenhuma imagem é enviada ao GHCR.
- **CA10 (R10, R11)** — Dado um push em `main`, quando o workflow roda, então o GHCR recebe `edge` e `sha-<curto>` com labels OCI e o log de subida mostra a versão `edge`; dado a tag `v0.1.0`, então recebe `0.1.0`, `0.1` e `latest` e o log mostra `0.1.0`.
- **CA11 (R12)** — Dado uma imagem publicada, quando se roda `gh attestation verify oci://ghcr.io/felipecaninnovaes/legarr:<tag> --owner felipecaninnovaes`, então a verificação passa, e o SBOM está disponível no registry.
- **CA12 (R13)** — Dado uma imagem com CVE crítica corrigível, quando o scan roda, então o job falha e nada é publicado.
- **CA13 (R7, R15)** — Dado o `docker-compose.example.yml` copiado sem alterações além da mídia, quando se roda `docker compose up`, então o legarr sobe, cria o `config.yaml` e `media_roots` efetivo é `/data`.

## Casos de borda e erros
- `PUID`/`PGID` vazios: usam o padrão `1000`. Valores não numéricos ou negativos: R4.
- `PUID=0`: aceito (roda como root), como nas imagens das *arr; o README desaconselha.
- `PUID`/`PGID` que já existem na imagem (ex.: GID de um grupo do Alpine): o entrypoint reaproveita ou altera sem falhar.
- `/config` montado de um host com arquivos de outro dono: o entrypoint corrige só o dono de `/config` e do que estiver nele; não toca na mídia.
- `/config` somente leitura: o legarr falha como hoje ao criar o arquivo, com a mensagem de erro existente; o entrypoint não esconde o erro.
- Container iniciado já sem root (`user:` no compose): fora de escopo; o entrypoint não precisa suportar, mas não deve entrar em loop nem esconder o erro.
- Build de `arm64` por emulação lento: o binário Go é compilado por cross-compile no estágio nativo, sem QEMU para o Go.
- Registry fora do ar ou scan sem acesso à base de CVEs: o job falha; não há publicação parcial de tags.
- Tag git que não segue `vX.Y.Z` (ex.: `v1.0.0-rc1`): fora do padrão do R10; publica só a tag exata, sem mover `latest`.

## Invariantes (o que não pode mudar)
- Contrato do `config.yaml` e das variáveis `LEGARR_*` (ADR 0004): a imagem só define `LEGARR_CONFIG_DIR=/config`.
- `LEGARR_ADDR` padrão `:6868` e o formato de `GET /api/health`.
- O legarr nunca roda como root por padrão dentro do container.
- Legendas continuam gravadas com `0644` e sem sobrescrever (spec 0001).
- `just check` continua sem depender de Docker; o build da imagem fica no CI e numa receita `just` opcional.
- O workflow `ci` existente continua igual; a imagem tem workflow próprio.

## Restrições
- Imagem final pequena: alvo de até ~150 MB descomprimida em `amd64`.
- Sem segredos na imagem nem nos logs do build; o push usa o `GITHUB_TOKEN`.
- Dependências novas só no CI (actions oficiais da Docker, GitHub e do scanner); nenhuma dependência Go nova para o subcomando `healthcheck`.
- O workflow precisa rodar em forks sem segredos (PR só constrói e testa).

## Questões em aberto
- [ ] Scanner: Trivy ou Grype? (decidir no `/plan`; ambos têm licença compatível).
- [ ] Entrypoint em shell (busybox `adduser`/`su-exec`) ou subcomando Go que faz `setuid`? Decidir no `/plan`; pode merecer ADR se mudar o modelo de execução.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-27 | Criação e aprovação | Entrevista `/spec` |
| 2026-12-27 | Status → implementada | PR #5 mergeado; `edge`/`sha-6e4dfda` e a release `v0.1.0` publicadas no GHCR, com CA10 e CA11 conferidos |
