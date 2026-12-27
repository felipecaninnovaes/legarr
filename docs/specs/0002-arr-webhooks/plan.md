# 0002 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
Um pacote novo, `internal/arr`, concentra o que é específico das *arr: o formato do webhook, os `path_mappings` e o cliente do rescan. O núcleo (`internal/translation`) ganha só a noção de **origem** de um job (`Trigger`) e uma porta nova, `Rescanner`, chamada pelo worker quando um job com origem termina `done`. `internal/httpapi` ganha a rota `POST /api/webhooks/{name}`, e `cmd/legarr` liga tudo. A regra hexagonal continua: o núcleo não importa `internal/arr`.

**Configuração (R1, R12).** `Config.Instances []Instance`, com `Instance{Name, Type, URL, APIKey Secret, WebhookToken Secret, PathMappings []PathMapping{From, To}}`. `api_key` e `webhook_token` usam o tipo `config.Secret` que já existe (`internal/config/config.go:50-71`), o que cobre o CA3 sem código novo de redação. A validação das instâncias fica em `decode`, e não em `validate`, porque só ali há o YAML para citar a linha com `position(data, "$.instances[i].name")` (padrão de `config.go:142-144`). Regras: `name` casa com `^[a-z0-9-]+$` e é único; `type` é `sonarr` ou `radarr`; `url` é http(s) com host (mesma checagem do `translator.base_url`); `api_key` não vazia; `webhook_token`, se preenchido, com pelo menos 32 caracteres (a rota não tem rate limit); `from` e `to` absolutos. Não há variável de ambiente para instâncias (fora de escopo). O `default.yaml` ganha um bloco `instances: []` comentado com um exemplo.

**Webhook (R2–R8, R13).** `httpapi` recebe `Options.Instances []arr.Instance` (tipo, token e mapeamentos, sem a API key). O handler segue esta ordem:
1. **Autenticação (R2):** procura a instância pelo `{name}` e lê `r.BasicAuth()`. A senha é comparada com `subtle.ConstantTimeCompare` contra o token. Instância inexistente ou sem token compara contra um valor fixo e falha. Toda falha responde `401` com `WWW-Authenticate: Basic realm="legarr"` e o mesmo corpo `{"error":"unauthorized"}`. Ela vem antes de tudo, para não revelar nada a quem não se autenticou (nem o `503`).
2. **Configurado? (R8):** `503` com `missing`, reusando `translationsHandler.available` (`internal/httpapi/translations.go:76`).
3. **Entrada (R3):** `Content-Type` igual ao de `POST /api/translations` (`translations.go:90`); `http.MaxBytesReader` de 1 MiB; JSON malformado → `400`.
4. **Evento (R4, R5):** `arr.ParseWebhook(type, body)` devolve um `arr.Event{Kind, Path, ItemID}`, em que `Kind` é `test`, `import` ou `ignored`. Sonarr lê `episodeFile.path` e `series.id`; Radarr lê `movieFile.path` e `movie.id` (não `movie.filePath`, que vem vazio no `Download`).
5. **Caminho (R6):** `arr.MapPath(mappings, path)` escolhe o `from` mais longo que seja prefixo em fronteira de diretório (`p == from || strings.HasPrefix(p, from+"/")`, com `from` e `to` passados por `filepath.Clean`).
6. **Submissão (R7, R13):** `Service.SubmitTriggered(path, Trigger)`. Os códigos `202`/`200`/`400` e o formato do job são os mesmos de `POST /api/translations`.

**Payload confirmado no código-fonte** (Sonarr e Radarr, branch `develop`, `src/NzbDrone.Core/Notifications/Webhook/`): `eventType` é um enum serializado como string em PascalCase (`Test`, `Download`, `Grab`, `Rename`, `EpisodeFileDelete`, `Health`…); `episodeFile.path` e `movieFile.path` são absolutos (`Path.Combine(series.Path, RelativePath)`); `isUpgrade` é bool; o webhook manda `Content-Type: application/json` e usa Basic auth quando *Username* ou *Password* estão preenchidos. As fixtures em `internal/arr/testdata/` seguem esses campos. Como elas foram montadas a partir do código, e não capturadas, o teste manual do README confere com uma *arr real.

**Núcleo: origem e rescan (R9–R11, R13).**
- `translation.Trigger{Instance, Event string; Kind TriggerKind ("series"|"movie"); ItemID int}` (ItemID 0 = ausente) e `translation.Rescan{Status RescanStatus ("pending"|"ok"|"failed"); Reason string}`. `Job` ganha `Trigger *Trigger` e `Rescan *Rescan`, ambos nil em jobs manuais (CA19).
- Porta nova em `ports.go`: `Rescanner interface { Rescan(ctx context.Context, instance string, itemID int) error }`, que `internal/arr` implementa sem importar o núcleo. `NewService` ganha um `Rescanner` opcional (nil = nunca há rescan).
- `SubmitTriggered` compartilha a lógica de `Submit` (`service.go:61`). No caminho de dedup, se o job existente não tem `Trigger`, ele recebe o desta chamada (R13). Se já tem, nada muda: vale o primeiro.
- Em `process` (`service.go:126`), depois do resultado: se `done` e `Trigger != nil`, o job fica com `Rescan{pending}` e o worker chama o `Rescanner` **no próprio worker**. `ItemID == 0` vira `failed/missing_id` sem chamada. Erro vira `failed` com o texto do erro e um `slog.Warn`. O job continua `done` em qualquer caso (R10). `FinishedAt` marca o fim da tradução; o rescan não o altera.
- O rescan roda no worker, e não numa goroutine à parte, porque o timeout de 30 s do adapter limita a espera (casos de borda: "sem prender o worker além disso") e assim não sobra goroutine solta no shutdown.

**Adapter de rescan (R9, R10, R12).** `arr.Client{URL, APIKey, Type, HTTP *http.Client}` com `Timeout: 30s` (campo exportado, para o teste de timeout usar milissegundos). `POST {url}/api/v3/command` com `X-Api-Key` e `{"name":"RescanSeries","seriesId":N}` ou `{"name":"RescanMovie","movieId":N}` (nomes de `RescanSeriesCommand.SeriesId` e `RescanMovieCommand.MovieId`). Resposta não 2xx → erro `http_status: 401 Unauthorized` (sem o corpo). Erros de rede passam pela mesma troca da chave por `***` do adapter OpenAI (`internal/openai/openai.go:167`), cobrindo o CA21 mesmo que a URL ou a mensagem ecoem a chave. Um `arr.Rescanners` (map nome → `*Client`) implementa a porta e escolhe pelo `Trigger.Instance`.

**API (R11).** `jobResponse` ganha `trigger` e `rescan` com `omitempty`, montados por `newJobResponse` (`translations.go:49`):
```json
"trigger": {"instance": "sonarr-tv", "event": "Download", "series_id": 42},
"rescan":  {"status": "failed", "reason": "http_status: 401 Unauthorized"}
```
Radarr usa `movie_id`. O `reason` do rescan é só o código: `missing_id`, `request_failed: timeout`, `request_failed: connection error`, `http_status: 401 Unauthorized`. O erro completo, que cita a URL da *arr, vai só para o log: o adapter devolve um erro com o método `Reason()`, que o núcleo usa quando existe. O cliente não segue redirects, porque o Go reenvia o `X-Api-Key` para outro host. O rescan em andamento roda com `context.WithoutCancel` para não ser interrompido no shutdown; o timeout de 30 s o limita.

Padrões seguidos: testes de tabela com `httptest` e o `Service` real (`internal/httpapi/translations_test.go:58-77`); `Secret` para segredos; `position()` para erros com linha; dados falsos nos testes do núcleo (`internal/translation/fakes_test.go`).

Pontos a **não** copiar: `validate()` não cita a linha (ex.: `media_roots` relativo). Não vale corrigir isso aqui (fora de escopo), mas as regras novas não vão para lá.

## Respostas às questões em aberto da spec
- **Upgrade apaga a `.pt-BR` antiga?** Sim, se ela estiver registrada. `ExtraFileService.Handle(EpisodeFileDeletedEvent)` (Sonarr; Radarr igual com `MovieFileDeletedEvent`) manda à lixeira todo *extra file* registrado do arquivo removido, para qualquer motivo exceto `NoLinkedEpisodes`, inclusive `Upgrade`. Só os registrados no banco são tocados. Como o rescan (R9) registra a `.pt-BR`, no upgrade a *arr a remove e o arquivo novo é traduzido normalmente. Sem rescan bem-sucedido, a legenda antiga fica e o job termina `output_exists`, como a spec já prevê. Não foi confirmado no código que só o rescan registra a legenda (`ExistingExtraFileService`), mas isso não muda o plano.
- **`ImportComplete`:** **não existe como `eventType`**. No Sonarr v4, o evento *On Import Complete* manda `eventType: "Download"` com `episodeFiles` (lista) no lugar de `episodeFile`. Pela spec como está (R5/CA10), esse payload responderia `400`, e o Sonarr marcaria o webhook com falha sempre que a opção estivesse ligada. **Proposta (pede ajuste na spec):** `Download` sem `episodeFile` mas com a lista `episodeFiles` é tratado como *import complete* e responde `200 {"status":"ignored"}`, sem job. Os arquivos chegam pelos `Download` por arquivo (*On File Import* / *On File Upgrade*), e o README diz quais opções ligar. `Download` sem nenhum dos dois continua `400`. Não foi confirmado no código se os dois eventos saem juntos ou se um substitui o outro: isso fica para o teste manual.
- **Instâncias só no arquivo:** → **ADR 0005**, que estende o 0004. O 0004 fixa como contrato que cada chave tem uma variável de ambiente, e esta é a primeira exceção, junto com a primeira lista de objetos com segredos no arquivo. Um ADR novo deixa o motivo registrado. O 0004 não é editado, porque ADR aceito é imutável (`.claude/rules/specs.md`), e o 0005 cita o 0004.
- **Token próprio × API key global:** fora desta fatia. A proposta da spec (manter o token por instância) entra no ADR 0005 como consequência.

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| Token na URL (`?token=`) ou num header próprio | Fica em logs de proxy e no histórico. Basic auth é o que o formulário de webhook das *arr oferece nativamente. |
| Comparar o usuário do Basic auth | A spec diz que ele é ignorado; exigir usuário só cria um jeito a mais de errar a configuração. |
| Rescan numa goroutine separada por job | Goroutines soltas no shutdown e testes não determinísticos; o timeout de 30 s já limita o custo no worker. |
| Nova tentativa do rescan | Fora de escopo (R10); a próxima importação ou o rescan periódico da *arr resolvem. |
| Parser do payload dentro de `httpapi` | Espalharia o conhecimento das *arr. Em `internal/arr` ficam o payload, o cliente e os mapeamentos, juntos e testados sem HTTP. |
| `path_mappings` no núcleo | Mapeamento é detalhe de integração. O núcleo só recebe o caminho como o legarr o vê e continua validando com `media_roots`. |
| Mudar a assinatura de `Submit` para receber `*Trigger` | Quebraria os chamadores e testes da 0001. `SubmitTriggered` é aditivo, e os dois métodos compartilham a implementação. |
| `movie.filePath` no Radarr | Vem vazio no `Download` (`BuildOnDownloadPayload` não passa o arquivo); `movieFile.path` é o campo certo. |
| Variáveis de ambiente com índice (`LEGARR_INSTANCES_0_URL`) | Fora de escopo; ruim de usar e de validar. Ver ADR 0005. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `docs/adr/0005-*.md`, `docs/adr/README.md` | instâncias só no `config.yaml` | R1 |
| `internal/config/config.go`, `default.yaml` | `Instances`, decodificação e validação com linha, exemplo comentado | R1, R12 |
| `internal/arr/webhook.go` (novo) | `ParseWebhook`, `Event`, fixtures em `testdata/` | R4, R5 |
| `internal/arr/paths.go` (novo) | `MapPath` | R6 |
| `internal/arr/client.go` (novo) | `Client.Rescan`, `Rescanners`, redação da chave | R9, R10, R12 |
| `internal/translation/ports.go`, `service.go` | `Trigger`, `Rescan`, porta `Rescanner`, `SubmitTriggered`, rescan no worker | R9–R11, R13 |
| `internal/httpapi/webhooks.go` (novo), `server.go`, `translations.go` | rota, autenticação, `trigger`/`rescan` no job | R2–R8, R11 |
| `cmd/legarr/main.go` | monta `arr.Rescanners` e passa as instâncias ao handler | R8, R9 |
| `README.md`, `CHANGELOG.md`, `docs/architecture.md` | configurar o webhook na *arr, teste manual, porta `Rescanner` e `internal/arr`, integrações sem as variáveis `SONARR_*` previstas | — |

## Contratos alterados
Tudo aditivo; nada da 0001 muda.
- **HTTP novo:** `POST /api/webhooks/{name}` → `202`/`200` com o job, `200 {"status":"ignored"}`, `200 {"status":"ok"}` no `Test`, `400`/`401`/`415`/`503` com `{"error"}`.
- **Job:** campos opcionais `trigger {instance, event, series_id|movie_id}` e `rescan {status, reason?}`.
- **`config.yaml`:** chave nova `instances` (ver ADR 0005). Um arquivo da 0001 continua válido (`instances` ausente = lista vazia). Um arquivo com `instances` falha numa versão antiga (downgrade não é suportado, ADR 0004).
- **Chamada externa nova:** `POST {url}/api/v3/command` nas *arr configuradas.

## Estratégia de teste
| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R1 / CA1, CA2 | unitário (tabela: nome repetido, `lidarr`, url sem esquema, `from` relativo, nome inválido; erro cita arquivo e `[linha:coluna]`) | `internal/config/config_test.go::TestInstances`, `TestInstancesInvalid` |
| R1 / CA2 (subida) | integração do `main` (código ≠ 0) | `cmd/legarr/main_test.go::TestInvalidInstanceStops` |
| R12 / CA3 | unitário (`fmt %v/%+v/%#v`, `slog`, JSON) | `config_test.go::TestInstanceSecretsRedacted` |
| R4, R5 / CA6–CA10 | unitário com fixtures | `internal/arr/webhook_test.go::TestParseWebhook` |
| R6 / CA11, CA12 | unitário (tabela) | `internal/arr/paths_test.go::TestMapPath` |
| R9, R10, R12 / CA16, CA18, CA21 (adapter) | `httptest` (corpo, header, 500, timeout, 401 ecoando a chave) | `internal/arr/client_test.go::TestRescan` |
| R9–R11, R13 / CA16, CA17, CA19, CA20 (núcleo) | unitário com runner e rescanner falsos | `internal/translation/service_test.go::TestRescanAfterDone`, `TestNoRescan`, `TestRescanFailureKeepsDone`, `TestTriggerAdoptsManualJob` |
| R2 / CA4 | HTTP (tabela; corpos idênticos; nenhum job) | `internal/httpapi/webhooks_test.go::TestWebhookAuth` |
| R3 / CA5 | HTTP | `webhooks_test.go::TestWebhookInput` |
| R4–R7 / CA6–CA14 | HTTP com fixtures e mapeamento | `webhooks_test.go::TestWebhookEvents`, `TestWebhookPaths`, `TestWebhookDedup` |
| R8 / CA15 | HTTP (não configurado) | `webhooks_test.go::TestWebhookUnconfigured` |
| R9–R12 / CA16–CA21 (ponta a ponta) | HTTP + *arr falsa `httptest` + log capturado | `webhooks_test.go::TestWebhookRescan`, `TestWebhookSecretsNeverLeak` |
| Manual | Sonarr/Radarr reais | README, seção "Webhook do Sonarr/Radarr" |

## Riscos e mitigação
- **Fixtures divergirem do payload real.** Campos confirmados no código-fonte e teste manual documentado. O parser só lê os quatro campos de que precisa e ignora o resto.
- **`ImportComplete` responder `400`.** Tratado pela proposta acima (depende de ajuste na spec).
- **Rescan lento segura a fila por até 30 s por job.** Aceito pela spec; season pack de 20 episódios com a *arr fora do ar = até 10 min extras. Registrado no README.
- **Enumeração de instâncias.** O mesmo `401` e a comparação em tempo constante contra um valor fixo para instância inexistente. O tempo de busca no map é desprezível.
- **Vazamento da API key pela *arr.** O corpo da resposta de erro nunca é lido para a mensagem, e o texto do erro passa por redação (CA21).

## Rollback
Reverter o PR. Sem migração: nada é persistido. Quem já adicionou `instances` ao `config.yaml` precisa removê-las antes de voltar à versão anterior, porque o modo estrito rejeita a chave. Para desligar só o webhook sem reverter, basta remover o `webhook_token` (as chamadas passam a responder `401`) ou a conexão na *arr.

## Decisões que viram ADR
- → ADR 0005: instâncias das *arr só no `config.yaml`, sem variáveis de ambiente (estende o 0004), e token de webhook por instância.
