# 0002 — Tradução automática por webhook do Sonarr/Radarr

- **Status:** implementada
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-27
- **ADRs relacionados:** [0003](../../adr/0003-go-react-single-binary-stack.md), [0004](../../adr/0004-config-file-yaml.md)

## Contexto e problema
A [spec 0001](../0001-file-translation-core/spec.md) entregou o núcleo: dado o caminho de um vídeo, o legarr traduz uma legenda existente para pt-BR. Mas alguém precisa chamar `POST /api/translations` à mão para cada episódio ou filme. Quem administra um servidor de mídia espera o fluxo das *arr: o arquivo é importado e o resto acontece sozinho.

Esta spec liga o legarr ao **Connect → Webhook** do Sonarr e do Radarr. Cada importação ou upgrade enfileira a tradução do arquivo importado. Quando a legenda é gravada, o legarr pede à *arr um rescan, para que ela reconheça a `.pt-BR`.

## Objetivos
- Traduzir automaticamente, sem intervenção manual, cada arquivo que o Sonarr ou o Radarr importar ou atualizar.
- Suportar várias instâncias nomeadas (ex.: um Sonarr para séries e outro para anime) com caminhos diferentes dos do legarr.
- Fazer a *arr reconhecer a legenda gerada logo após a gravação.
- Não criar uma porta de entrada sem autenticação: cada instância se autentica com seu próprio token.

## Fora de escopo
- Varredura da biblioteca existente (episódios e filmes importados antes do webhook) e consulta periódica à API das *arr.
- Eventos além de importação e upgrade: Grab, Rename, Delete, Health, *import complete* (R5) etc. são aceitos e ignorados.
- Agrupar rescans (ex.: um só por season pack).
- Sobrescrever a `.pt-BR` de um release antigo num upgrade (continua `output_exists`).
- Autenticação das demais rotas da API (`/api/translations`); fica para a spec de autenticação.
- Variáveis de ambiente para as instâncias: elas só existem no `config.yaml`.
- Persistência: o job e o rescan pendente se perdem se o servidor reiniciar.
- UI para configurar instâncias ou acompanhar jobs.
- Lidarr, Readarr e outras *arr.

## Requisitos
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | O `config.yaml` deve aceitar uma lista `instances`, em que cada item tem `name` (único, `[a-z0-9-]+`), `type` (`sonarr` ou `radarr`), `url` (http/https), `api_key`, `webhook_token` (opcional; quando preenchido, com pelo menos 32 caracteres) e `path_mappings` (lista de `{from, to}` com caminhos absolutos). Valor inválido, nome repetido ou tipo desconhecido impede o servidor de subir, com erro que cita arquivo e linha, como no CA27 da 0001. | obrigatório |
| R2 | `POST /api/webhooks/{name}` deve exigir Basic auth em que a **senha** é o `webhook_token` da instância (o usuário é ignorado), comparada em tempo constante. Instância inexistente, instância sem `webhook_token`, credencial ausente ou errada: todos respondem `401` com o mesmo corpo, sem criar job e sem revelar qual foi o motivo. | obrigatório |
| R3 | O webhook deve exigir `Content-Type: application/json` (senão `415`) e aceitar corpo de até 1 MiB (senão `400`). JSON malformado responde `400`. | obrigatório |
| R4 | Pelo campo `eventType`: `Test` responde `200` sem criar job; `Download` (importação, inclusive com `isUpgrade: true`) cria o job; qualquer outro valor responde `200` com `{"status": "ignored"}` sem criar job. | obrigatório |
| R5 | O caminho do vídeo vem do arquivo importado no payload: `episodeFile` para instâncias `sonarr` e `movieFile` para `radarr`. Um `Download` do Sonarr sem `episodeFile` mas com a lista `episodeFiles` é o evento *On Import Complete* do Sonarr v4, que usa o mesmo `eventType`. Ele responde `200` com `{"status": "ignored"}` sem criar job, porque os arquivos já chegam pelos `Download` de cada arquivo. Se o objeto esperado faltar ou não trouxer caminho (ex.: payload de Radarr enviado a uma instância `sonarr`), a resposta é `400` sem criar job. | obrigatório |
| R6 | Antes da validação, o caminho passa pelos `path_mappings` da instância: vale o `from` mais longo que for prefixo do caminho **em fronteira de diretório** (`/data/tv` casa com `/data/tv/x.mkv`, mas não com `/data/tv2/x.mkv`) e é trocado pelo `to`. Sem mapeamento que case, o caminho segue como veio. | obrigatório |
| R7 | O caminho mapeado passa pela mesma validação e deduplicação da 0001 (R12, R13): fora de `media_roots`, inexistente, diretório ou extensão desconhecida responde `400`; vídeo com job `queued`/`running` responde `200` com o job existente; caso contrário, `202` com o job, no mesmo formato de `POST /api/translations`. | obrigatório |
| R8 | Enquanto o legarr não estiver configurado (R15 da 0001), o webhook autenticado responde `503` com a lista do que falta. | obrigatório |
| R9 | Quando um job criado por webhook termina como `done`, o legarr deve pedir rescan à instância de origem: `POST {url}/api/v3/command` com header `X-Api-Key` e corpo `{"name": "RescanSeries", "seriesId": <id>}` (Sonarr) ou `{"name": "RescanMovie", "movieId": <id>}` (Radarr), com o ID do payload. Jobs `skipped` ou `failed` não geram rescan. | obrigatório |
| R10 | Se o rescan falhar (erro de rede, timeout, resposta não 2xx), o job continua `done` e o erro fica registrado no job e no log, como aviso. Não há nova tentativa. Timeout do rescan: 30 s. | obrigatório |
| R11 | `GET /api/translations/{id}` deve mostrar, para jobs de webhook, a origem (`trigger`: instância, evento e ID da série/filme) e o estado do rescan (`rescan`: `pending`, `ok` ou `failed`, com `reason` em caso de falha). Jobs criados por `POST /api/translations` não têm esses campos nem geram rescan. | obrigatório |
| R12 | `api_key` e `webhook_token` nunca aparecem em logs, respostas da API ou mensagens de erro, nem quando a *arr os ecoa numa resposta de erro. | obrigatório |
| R13 | Se o webhook chegar para um vídeo que já tem job `queued`/`running` sem origem de webhook (ex.: criado à mão), o job existente passa a ter o `trigger` dessa instância e, se terminar `done`, gera o rescan. | desejável |

## Critérios de aceite
Cada critério vira pelo menos um teste. "*arr falsa" é um servidor `httptest` que imita `POST /api/v3/command`. Os payloads de teste seguem os exemplos reais do Sonarr v4 e do Radarr v5 (fixtures em `testdata/`).

**Configuração (R1, R12)**
- **CA1 (R1)** — Dado um `config.yaml` com uma instância `sonarr` e uma `radarr`, cada uma com `path_mappings`, quando a configuração é carregada, então as duas ficam disponíveis com todos os campos.
- **CA2 (R1)** — Dado um `config.yaml` com nome repetido, `type: lidarr`, `url` sem esquema ou `path_mappings.from` relativo, quando o servidor sobe, então ele encerra com código ≠ 0 e uma mensagem que cita o arquivo e a linha.
- **CA3 (R12)** — Dada uma instância com `api_key` e `webhook_token`, quando a configuração é impressa, logada ou serializada, então nenhum dos dois valores aparece.

**Autenticação e entrada (R2, R3)**
- **CA4 (R2)** — Dado um webhook com Basic auth correto, então ele é processado. Dados: sem `Authorization`, senha errada, usuário qualquer com senha certa de **outra** instância, instância inexistente e instância sem `webhook_token`; então todos respondem `401` com corpos idênticos e nenhum job é criado.
- **CA5 (R3)** — Dado um webhook autenticado com `Content-Type: text/plain`, então `415`. Com corpo de 2 MiB, então `400`. Com JSON malformado, então `400`. Em nenhum caso há job.

**Eventos e payload (R4, R5)**
- **CA6 (R4)** — Dado `eventType: Test`, então `200` e nenhum job.
- **CA7 (R4, R5)** — Dado um payload `Download` do Sonarr cujo `episodeFile` aponta para um episódio existente, então `202` com `status: queued` e `path` igual ao arquivo do episódio.
- **CA8 (R4, R5)** — Dado um payload `Download` do Radarr com `isUpgrade: true` numa instância `radarr`, então `202` com o job do filme.
- **CA9 (R4)** — Dado `eventType: Grab` (ou `Rename`, `EpisodeFileDelete`, `Health`), então `200` com `{"status": "ignored"}` e nenhum job.
- **CA10 (R5)** — Dado um payload `Download` de Radarr numa instância `sonarr`, ou um `Download` sem caminho do arquivo, então `400` e nenhum job. Dado um `Download` do Sonarr com `episodeFiles` e sem `episodeFile`, então `200` com `{"status": "ignored"}` e nenhum job.

**Caminhos (R6, R7)**
- **CA11 (R6)** — Dados os mapeamentos `/data → /mnt` e `/data/tv → /tv`, quando chega `/data/tv/Show/S01E01.mkv`, então o job usa `/tv/Show/S01E01.mkv` (prefixo mais longo). Quando chega `/data/tv2/x.mkv`, então vira `/mnt/tv2/x.mkv`, e não `/tv2/x.mkv`.
- **CA12 (R6, R7)** — Dado um caminho sem mapeamento que case e que já esteja em `media_roots`, então ele é aceito sem alteração.
- **CA13 (R7)** — Dado um caminho que, depois do mapeamento, fica fora de `media_roots` (ou não existe), então `400` com mensagem e nenhum job.
- **CA14 (R7)** — Dado um job `queued`/`running` para o vídeo, quando o mesmo webhook chega de novo, então `200` com o mesmo `id`.
- **CA15 (R8)** — Dado o legarr sem `translator.model`, quando chega um webhook autenticado, então `503` com `missing`.

**Rescan (R9–R11)**
- **CA16 (R9, R11)** — Dado um webhook do Sonarr com `series.id: 42` e um tradutor falso, quando o job termina `done`, então a *arr falsa recebe exatamente um `POST /api/v3/command` com `X-Api-Key` da instância e corpo `{"name":"RescanSeries","seriesId":42}`, e o `GET` do job mostra `rescan.status: ok` e `trigger` com instância, evento e ID. O mesmo vale para Radarr com `RescanMovie`/`movieId`.
- **CA17 (R9)** — Dado um webhook cujo job termina `skipped` (ex.: já tem português) ou `failed`, então a *arr falsa não recebe nenhuma chamada.
- **CA18 (R10)** — Dada uma *arr falsa que responde `500`, ou que não responde dentro do timeout, quando o job termina, então o job fica `done`, com `rescan.status: failed` e um `reason` que explica a falha, e há um aviso no log.
- **CA19 (R11)** — Dado um job criado por `POST /api/translations`, quando termina `done`, então nenhuma *arr é chamada e o `GET` não traz `trigger` nem `rescan`.
- **CA20 (R13)** — Dado um job `running` criado à mão para `/tv/a.mkv`, quando chega um webhook para o mesmo arquivo, então `200` com o mesmo `id`, o job passa a ter `trigger`, e o rescan acontece quando ele termina `done`.

**Segredos (R12)**
- **CA21 (R12)** — Dada uma *arr falsa que responde `401` ecoando a `api_key` no corpo, e webhooks enviados com o token, quando o job termina, então nem a `api_key` nem o `webhook_token` aparecem nos logs, no `rescan.reason` nem em qualquer resposta da API.

## Casos de borda e erros
- **Entrada vazia ou inválida:** corpo vazio ou sem `eventType` → `400`. `eventType` com caixa diferente (`download`) → tratado como desconhecido (`200 ignored`), porque as *arr usam valores fixos. `series.id`/`movie.id` ausente num `Download` válido → o job é criado, mas o rescan termina `failed` com motivo `missing_id`.
- **Caminhos:** `to` com barra final ou sem (`/tv/` vs `/tv`) dá o mesmo resultado. Mapeamento cujo `from` é igual ao caminho inteiro de um arquivo não faz sentido e simplesmente não casa como diretório. Caminhos no estilo Windows (`C:\...`) vindos de uma *arr no Windows não são suportados e falham na validação com `400`.
- **Falha de dependência externa:** *arr fora do ar ou com API key errada no rescan → R10. *arr que demora → timeout de 30 s, sem prender o worker além disso.
- **Concorrência e repetição:** a *arr reenvia o webhook (retry dela) → deduplicação (CA14) ou, se o job já terminou, um novo job que termina `skipped` (`already_has_portuguese` ou `output_exists`) sem rescan. Season pack com N episódios → N jobs na fila, um de cada vez, com N rescans (um por job).
- **Upgrade com o mesmo nome de arquivo:** a `.pt-BR` do release antigo continua lá, e o job termina `skipped/output_exists` (invariante da 0001). Ver questão em aberto sobre a *arr apagar essa legenda no upgrade.
- **Reinício:** um job ou rescan pendente se perde; a *arr não reenvia o webhook. Aceito nesta fatia (sem persistência).

## Invariantes (o que não pode mudar)
- O contrato de `POST /api/translations` e `GET /api/translations/{id}` da 0001 continua válido. Os campos `trigger` e `rescan` são aditivos e só aparecem em jobs de webhook.
- O legarr **nunca** modifica, renomeia ou apaga o vídeo nem legendas existentes, também nos upgrades.
- O núcleo (`internal/translation`) continua sem importar adapters: a chamada de rescan fica atrás de uma porta.
- Segredos não aparecem em logs nem em respostas (R16 da 0001, estendido no R12).
- `GET /api/health` e o fallback da SPA continuam como estão.

## Restrições
- **Segurança:** o token é comparado com `subtle.ConstantTimeCompare`. A resposta `401` não diferencia instância inexistente de senha errada. A validação de `media_roots` continua valendo para os caminhos do webhook. O `url` da instância vem só da configuração do operador.
- **Compatibilidade:** usar a API `v3` (Sonarr v3/v4 e Radarr v3+ a expõem) e o formato de webhook do Sonarr v4 e do Radarr v5. O nome dos campos do payload será confirmado com exemplos reais no `/plan`.
- **Testes sem rede:** a *arr é sempre um `httptest`, e nenhum teste fala com Sonarr ou Radarr reais. O teste manual com uma *arr de verdade fica documentado no README.
- **Configuração:** as instâncias só existem no `config.yaml`, porque uma lista de objetos não cabe bem em variáveis de ambiente. O `/plan` decide se isso estende o ADR 0004 ou pede um ADR novo.
- **Desempenho:** o webhook responde depois de validar e enfileirar, sem esperar a tradução. O rescan roda depois do job, sem bloquear a resposta do webhook.

## Questões em aberto
- [x] Ao fazer upgrade, a *arr apaga a `.pt-BR` do release antigo quando ela já foi registrada como *extra file* (graças ao rescan)? Se apagar, o novo arquivo é traduzido normalmente. **Resposta ([plano](plan.md)):** sim. O `ExtraFileService` manda à lixeira os *extra files* registrados do arquivo removido, também no upgrade.
- [x] O Sonarr v4 tem o evento `ImportComplete` (pacote inteiro importado). Ele substitui ou complementa os `Download` por episódio? Se complementar, ignorá-lo (R4) não perde nada. **Resposta ([plano](plan.md)):** não há `eventType` próprio. O evento chega como `Download` com `episodeFiles`, e o R5 passa a ignorá-lo. Se ele substitui os eventos por arquivo ou sai junto com eles, o teste manual confirma.
- [x] Instâncias só no arquivo: estende o ADR 0004 (que lista uma variável de ambiente para cada chave) ou pede um ADR novo? Decidir no `/plan`. **Resposta:** ADR novo, o 0005.
- [ ] Quando vier a spec de autenticação geral (API key para `/api/*`), o webhook mantém o token próprio por instância ou passa a aceitar também a API key global? Proposta: manter o token por instância.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-27 | Criação e aprovação | — |
| 2026-12-27 | R1: `webhook_token` com pelo menos 32 caracteres. R10/R11: `rescan.reason` traz só o código (`request_failed: timeout`, `request_failed: connection error`, `http_status: …`), e o erro completo fica no log. O rescan não segue redirects. | Revisão de segurança: a rota não tem rate limit; o erro de rede expunha o endereço interno da *arr num endpoint sem autenticação; um redirect para outro host levaria o `X-Api-Key`. |
| 2026-12-27 | R5 e CA10: `Download` do Sonarr com `episodeFiles` (*import complete*) responde `200 ignored`, e não `400`. Questões em aberto respondidas. | No código do Sonarr, o *On Import Complete* usa `eventType: Download`, então pela regra antiga ele responderia `400` e o webhook apareceria como falho no Sonarr. |
| 2026-12-28 | Status → implementada | PR #4 mergeado e publicado na release `v0.1.0`; o status não tinha sido atualizado na época |
