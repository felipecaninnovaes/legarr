# 0002 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova.

- [x] **T1** — ADR 0005 (instâncias só no `config.yaml`)
  - Requisitos: R1 (pré-requisito)
  - Arquivos: `docs/adr/0005-arr-instances-in-config-file.md`, `docs/adr/README.md`
  - Teste: nenhum novo (docs)
  - Verificar: `just check`

- [x] **T2** — `config`: lista `instances` com validação e segredos
  - Requisitos: R1, R12
  - Arquivos: `internal/config/{config.go,default.yaml,config_test.go}`
  - Teste: `config_test.go::TestInstances` (CA1), `TestInstancesInvalid` (CA2: nome repetido, `type: lidarr`, url sem esquema, `from` relativo, nome fora de `[a-z0-9-]+`, `api_key` vazia; erro cita arquivo e linha), `TestInstanceSecretsRedacted` (CA3)
  - Verificar: `just test internal/config`

- [x] **T3** — `arr`: parser do webhook e `MapPath`
  - Requisitos: R4, R5, R6
  - Arquivos: `internal/arr/{webhook.go,paths.go,webhook_test.go,paths_test.go,testdata/*.json}`
  - Teste: `webhook_test.go::TestParseWebhook` (CA6–CA10: Test, Download Sonarr/Radarr com `isUpgrade`, Grab/Rename/EpisodeFileDelete/Health, `download` minúsculo, payload Radarr em instância Sonarr, sem caminho, `episodeFiles` → ignored, sem `eventType`, `series.id` ausente → ItemID 0); `paths_test.go::TestMapPath` (CA11, CA12, `to` com e sem barra, `from` igual ao arquivo)
  - Verificar: `just test internal/arr`

- [x] **T4** — `arr`: cliente de rescan
  - Requisitos: R9, R10, R12
  - Arquivos: `internal/arr/{client.go,client_test.go}`
  - Teste: `client_test.go::TestRescan` (CA16: corpo e `X-Api-Key` para Sonarr e Radarr; CA18: `500` e timeout curto; CA21: `401` ecoando a chave → erro sem a chave; `Rescanners` com instância desconhecida → erro)
  - Verificar: `just test internal/arr`

- [x] **T5** — Núcleo: `Trigger`, porta `Rescanner`, `SubmitTriggered` e rescan no worker
  - Requisitos: R9, R10, R11 (núcleo), R13
  - Arquivos: `internal/translation/{ports.go,service.go,service_test.go,fakes_test.go}`
  - Teste: `service_test.go::TestRescanAfterDone` (CA16: uma chamada com o `Trigger`; `Rescan.Status` `pending` → `ok`), `TestNoRescan` (CA17: `skipped`/`failed`; CA19: job manual sem `Trigger`/`Rescan`), `TestRescanFailureKeepsDone` (CA18: erro → `done` + `failed`, aviso no log; `ItemID` 0 → `missing_id` sem chamada), `TestTriggerAdoptsManualJob` (CA20)
  - Verificar: `just test internal/translation`

- [x] **T6** — `httpapi`: rota do webhook, autenticação e `trigger`/`rescan` no job
  - Requisitos: R2, R3, R4, R5, R6, R7, R8, R11
  - Arquivos: `internal/httpapi/{webhooks.go,webhooks_test.go,server.go,translations.go}`
  - Teste: `webhooks_test.go::TestWebhookAuth` (CA4), `TestWebhookInput` (CA5, corpo vazio), `TestWebhookEvents` (CA6–CA10), `TestWebhookPaths` (CA11–CA13), `TestWebhookDedup` (CA14), `TestWebhookUnconfigured` (CA15); `translations_test.go` continua passando sem mudança (invariante e CA19 na resposta)
  - Verificar: `just test internal/httpapi`

- [x] **T7** — Ligação no `main` e testes ponta a ponta com *arr falsa
  - Requisitos: R1 (subida), R9, R10, R11, R12, R13
  - Arquivos: `cmd/legarr/{main.go,main_test.go}`, `internal/httpapi/webhooks_test.go`
  - Teste: `main_test.go::TestInvalidInstanceStops` (CA2), `TestWebhookWired` (webhook → job → rescan na *arr falsa); `webhooks_test.go::TestWebhookRescan` (CA16–CA20 pela API), `TestWebhookSecretsNeverLeak` (CA21: log capturado e todas as respostas sem `api_key`/`webhook_token`)
  - Verificar: `just test ./cmd/legarr && just test internal/httpapi`

- [x] **T8** — Documentação
  - Requisitos: — (definição de pronto)
  - Arquivos: `README.md` (configurar Connect → Webhook: URL, usuário qualquer, senha = token, *On File Import* + *On File Upgrade*; teste manual com Sonarr/Radarr reais), `CHANGELOG.md`, `docs/architecture.md` (`internal/arr`, porta `Rescanner`, fluxo do webhook, tabela de integrações sem `SONARR_*`/`RADARR_*`)
  - Teste: nenhum novo
  - Verificar: `just check`

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T4/T5: a porta é `Rescanner.Rescan(ctx, instance string, itemID int)`, e não `Rescan(ctx, Trigger)`, para `internal/arr` não depender do núcleo. Os testes do rescan ficaram em `rescan_test.go`, e não em `service_test.go`. `NewService` ganhou o parâmetro `rescan` (nil = sem rescan).
- T1: o ajuste do R5/CA10 (*import complete*) foi feito na própria etapa de `/plan`, com aprovação do usuário, e sai no mesmo commit do plano.
- Revisão: depois do `/review`, `webhook_token` passou a exigir 32 caracteres, `rescan.reason` passou a trazer só o código, o cliente parou de seguir redirects e o rescan não é mais cancelado no shutdown. Testes: `TestInstancesInvalid/short_webhook_token`, `TestRescanDoesNotFollowRedirects`, `TestRescanErrorReason`, `TestRescanReasonAndLog`, `TestRescanSurvivesShutdown`.
- T7: os testes ponta a ponta pela API ficaram em `webhooks_test.go` (`TestWebhookRescan`, `TestWebhookNoRescan`, `TestWebhookRescanFailure`, `TestWebhookAdoptsManualJob`). O CA21 foi para `cmd/legarr/main_test.go::TestWebhookWiredSecretsNeverLeak`, que também cobre os logs da subida e substitui o `TestWebhookWired`.
