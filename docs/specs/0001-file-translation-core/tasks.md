# 0001 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova.

- [x] **T1** — ADR 0004 (YAML/config) e `ffmpeg` no devbox
  - Requisitos: R5, R14, R15 (pré-requisito)
  - Arquivos: `docs/adr/0004-config-file-yaml.md`, `docs/adr/README.md`, `devbox.json`, `devbox.lock`
  - Teste: nenhum novo (docs/ambiente); `ffmpeg -version` dentro do `devbox shell`
  - Verificar: `devbox run -- ffmpeg -version && just check`

- [x] **T2** — `internal/subtitle`: decodificação e SRT
  - Requisitos: R6, R8 (parte SRT), casos de borda de encoding
  - Arquivos: `internal/subtitle/{doc.go,decode.go,srt.go,decode_test.go,srt_test.go}`
  - Teste: `decode_test.go::TestDecode` (UTF-8, BOM UTF-8, UTF-16 BOM, Windows-1252); `srt_test.go::TestSRTRoundTrip` (CA13: contagem e tempos), `TestSRTParseError` (linha no erro), `TestSRTEmpty`
  - Verificar: `just test internal/subtitle`

- [x] **T3** — `internal/subtitle`: ASS/SSA e segmentação de tags
  - Requisitos: R6, R8
  - Arquivos: `internal/subtitle/{ass.go,tags.go,ass_test.go,tags_test.go,testdata/*.ass}`
  - Teste: `tags_test.go::TestSegments` (CA12: `{\an8}{\i1}Hello{\i0} there\Nfriend` → texto `Hello<1> there\nfriend`, render restaura as tags; marcadores faltantes reanexados; tags SRT `<i>`); `ass_test.go::TestASSRoundTrip` (cabeçalhos byte a byte, `Comment:` e `{\p1}` intocados, CRLF, `Format:` em outra ordem)
  - Verificar: `just test internal/subtitle`

- [x] **T4** — Idiomas, candidatas, detecção de português e escolha da origem
  - Requisitos: R1, R3, R4
  - Arquivos: `internal/translation/{lang.go,candidates.go,lang_test.go,candidates_test.go}`
  - Teste: `candidates_test.go::TestHasPortuguese` (CA2, CA3, CA4, externa vazia não conta — CA18), `TestSelectSource` (CA5–CA9, `und` inelegível), `TestDiscoverExternal` (nomes `<base>.<lang>[.forced|.sdh].<ext>`)
  - Verificar: `just test internal/translation`

- [x] **T5** — Porta `Translator` e pipeline de lotes
  - Requisitos: R6, R7, R17 (callback)
  - Arquivos: `internal/translation/{translate.go,translate_test.go,fakes_test.go}`
  - Teste: `translate_test.go::TestBatches` (CA11: 50/50/20, IDs sequenciais, 5 falas de contexto), `TestRetryThenSuccess` (CA14), `TestExhaustedRetries` (CA15: exatamente 3 chamadas, motivo de validação), `TestTranslatorError` (CA16), `TestProgressCallback`
  - Verificar: `just test internal/translation`

- [x] **T6** — Gravação atômica sem sobrescrever
  - Requisitos: R8
  - Arquivos: `internal/translation/{output.go,output_test.go}`
  - Teste: `output_test.go::TestOutputName` (CA17: `Show S01E01.mkv` → `.pt-BR.srt`/`.pt-BR.ass`), `TestWriteAtomicExisting` (CA18: arquivo intacto, `ErrOutputExists`), `TestWriteAtomicCleansTemp` (diretório sem escrita → erro e nenhum `.legarr-*.tmp`)
  - Verificar: `just test internal/translation`

- [x] **T7** — Porta `Prober` e `Runner` (um job do começo ao fim)
  - Requisitos: R2, R4, R5 (orquestração), R6, R7, R8
  - Arquivos: `internal/translation/{runner.go,runner_test.go}`, `fakes_test.go`
  - Teste: `runner_test.go::TestRun` em tabela com prober e tradutor falsos: CA1 (tradutor não chamado), CA4, CA5–CA10, CA12 (arquivo ASS gerado), CA13, CA15/CA16 (diretório sem `.pt-BR.*` nem `.tmp`), CA17, CA18, `empty_source`, `parse_error`, `probe_error`/`extract_error`
  - Verificar: `just test internal/translation`

- [x] **T8** — `Service`: validação de caminho, jobs em memória e fila com 1 worker
  - Requisitos: R11, R12, R13, R17
  - Arquivos: `internal/translation/{path.go,service.go,path_test.go,service_test.go}`
  - Teste: `path_test.go::TestResolveVideoPath` (CA21: fora da raiz, `..`, symlink para fora, diretório, inexistente, `.txt`; não UTF-8, relativo); `service_test.go::TestDedup` (CA23, inclusive por symlink), `TestFIFOSingleWorker` (CA24), `TestProgress` (CA31: `50/120` após o 1º lote), `TestGetUnknown`
  - Verificar: `just test internal/translation`

- [x] **T9** — `internal/config`: YAML, env, modelo padrão e `Secret`
  - Requisitos: R14, R15, R16
  - Arquivos: `internal/config/{config.go,default.yaml,config_test.go}`, `go.mod`, `go.sum`
  - Teste: `config_test.go::TestCreatesDefault` (CA25: `0600`, comentários, `Missing()` = 3 chaves), `TestEnvOverrides` (CA26), `TestInvalidYAML` e `TestWrongType` (CA27: erro cita arquivo e linha), `TestUnknownKey`, `TestSecretRedacted` (`fmt`, `slog`, JSON)
  - Verificar: `just test internal/config`

- [x] **T10** — Adapter OpenAI (chat completions)
  - Requisitos: R9, R16
  - Arquivos: `internal/openai/{openai.go,prompt.go,openai_test.go}`
  - Teste: `openai_test.go::TestTranslate` (CA29: `model`, mensagens, `Authorization` só com chave, resposta → `map[int]string`, cerca ```` ```json ````), `TestHTTPErrorScrubsKey` (401 ecoando a chave → erro sem a chave), `TestTimeout`
  - Verificar: `just test internal/openai`

- [x] **T11** — Adapter `ffprobe`/`ffmpeg` e integração real
  - Requisitos: R5, R8
  - Arquivos: `internal/ffmpeg/{ffmpeg.go,ffmpeg_test.go,integration_test.go,testdata/ffprobe-*.json}`
  - Teste: `ffmpeg_test.go::TestParseStreams` (fixture: subrip/ass/pgs, `language`, `title`, `forced`, `hearing_impaired`), `TestMissingBinary` (erro claro); `integration_test.go::TestEndToEndMKV` (CA30, `t.Skip` sem `ffmpeg`)
  - Verificar: `just test internal/ffmpeg`

- [x] **T12** — Rotas `/api/translations` no `httpapi`
  - Requisitos: R10, R11, R12, R15 (503)
  - Arquivos: `internal/httpapi/{server.go,translations.go,translations_test.go,server_test.go}`
  - Teste: `translations_test.go::TestCreateAndGet` (CA19), `TestGetNotFound` (CA20), `TestInvalidPath` (CA21 via HTTP), `TestInvalidBody` (CA22, corpo > 4 KiB), `TestDuplicateReturns200` (CA23), `TestUnconfigured503` (CA25: lista de `missing`); `server_test.go` atual inalterado (invariantes)
  - Verificar: `just test internal/httpapi`

- [x] **T13** — Ligação no `main`, docs e changelog
  - Requisitos: R14, R15, R16 (ponta a ponta)
  - Arquivos: `cmd/legarr/{main.go,main_test.go}`, `.env.example`, `README.md`, `docs/architecture.md`, `CHANGELOG.md`
  - Teste: `main_test.go::TestUnconfiguredStartup` (CA25: diretório vazio → arquivo criado, health 200, POST 503), `TestInvalidConfigFails` (CA27: `run` retorna erro com arquivo:linha), `TestSecretNeverLeaks` (CA28: provedor `httptest` 401 ecoando `sk-segredo`; logs em buffer, `reason` e respostas sem a chave)
  - Verificar: `just check`

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T1: o ADR 0004 entrou no commit do plano; aqui só o `ffmpeg`. Usei o pacote `ffmpeg-headless` (sem SDL/GTK), mais leve para o CI.
- T2: `tags.go` (segmentação e marcadores) entrou aqui porque o SRT já precisa dele; a T3 acrescenta o lado ASS. O SRT é renumerado ao gravar, e as linhas de tempo são mantidas.
- T3: as fixtures ASS ficaram inline nos testes em vez de `testdata/`.
- T4: no R3, a prioridade dentro do idioma ficou completa > forced/signs, depois comum > SDH, depois externa > embutida. Assim uma externa SDH ou forced perde para uma embutida completa (o R3 lista os critérios, mas não diz qual pesa mais). As portas `Track`/`Prober` foram para `ports.go` já nesta tarefa.
- T5: `Translator.Translate` devolve `[]Line` em vez de `map[int]string`, para o núcleo detectar IDs repetidos (R7). `BatchOptions.RetryDelay` (espera entre tentativas) foi incluído para não martelar o provedor em caso de 429/5xx; o padrão é definido na ligação.
- T6: a saída é gravada com `0644`, porque o Plex/Jellyfin costumam rodar com outro usuário. O gosec foi desligado só em `_test.go` (`.golangci.yml`), já que os testes manipulam temporários criados por eles mesmos.
- T7: novo código de motivo `read_error`, para falha ao ler uma legenda externa. O progresso é reportado também com `0/total` logo depois do parse, para o `GET` já mostrar o total.
- T8: para caminhos inexistentes fora das raízes, a validação responde "outside the media roots", e não "not found", para não revelar se o arquivo existe. A fila é uma fatia com sinal de despertar, não um canal de tamanho fixo, para não ter limite artificial.
- T9: o goccy não informa a linha em erros de tipos próprios, então `translator.timeout` é lido como texto e a linha é localizada com `yaml.PathString`. Arquivo vazio ou só com comentários vale como "usar os padrões" (o goccy zeraria a struct). Os comentários do `config.yaml` estão em inglês, como o resto das mensagens do binário.
- T10: as falas vão num objeto JSON montado à mão, em ordem de ID (o `map` do Go ordenaria "10" antes de "7"). A resposta é lida token a token para preservar IDs repetidos, que o núcleo então rejeita. `temperature` não é enviado, porque alguns modelos de raciocínio recusam esse parâmetro.
- T11: os caminhos vão para o ffmpeg com o prefixo `file:`, para que nomes como `-x.mkv` ou `concat:...` não sejam lidos como opções ou protocolos. O teste de integração também extrai uma faixa ASS (`TestProbeAndExtract`).
- T12: o `GET /api/translations/{id}` também responde 503 enquanto o legarr não está configurado, já que nesse estado não existem jobs. O `main.go` só foi ajustado à nova assinatura de `NewHandler`; a ligação completa fica na T13.
- T13: a ligação ficou em `newApp(configDir, static, log)`, testável sem subir o servidor. O prober e o intervalo entre tentativas (`retryDelay`, padrão 2 s) são variáveis do pacote, trocadas no teste do CA28. No desligamento, o servidor espera o worker terminar, e o job em andamento é cancelado pelo contexto.
- Revisão: faixas *Signs & Songs* em português (pelo título, mesmo sem a flag *forced*) também não contam como português no R1, porque só cobrem parte dos diálogos.
