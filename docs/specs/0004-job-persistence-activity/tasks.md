# 0004 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova.

## PR 1 — Persistência e API

- [x] **T1** — ADR 0008 (driver SQLite e migrações)
  - Requisitos: R1, R8, R9 (pré-requisito)
  - Arquivos: `docs/adr/0008-sqlite-driver-and-migrations.md`, `docs/adr/README.md`
  - Teste: nenhum novo (docs)
  - Verificar: `just check`

- [x] **T2** — `sqlite`: abertura, migrações e esquema
  - Requisitos: R1, R8, R9
  - Arquivos: `internal/sqlite/{open.go,migrations/0001_jobs.sql,open_test.go}`, `go.mod`, `go.sum`
  - Teste: `open_test.go::TestOpenCreates` (CA1), `TestOpenRejects` (CA9: inválido, versão maior, sem permissão, já aberto; bytes intactos), `TestMigrationIsAtomic` (CA10)
  - Verificar: `just test internal/sqlite`

- [x] **T3** — Porta `Store` e sua implementação
  - Requisitos: R1, R10 (consulta)
  - Arquivos: `internal/translation/{ports.go,service.go}` (tipos), `internal/sqlite/{store.go,store_test.go}`
  - Teste: `store_test.go::TestRoundTrip` (CA2), `TestUnfinishedOrder`, `TestFinishedPages` (CA11, CA12), `TestDeleteOnlyFinished`, `TestFinishedUsesIndex`, `BenchmarkFinished50k`
  - Verificar: `just test internal/sqlite`

- [x] **T4** — `Service` grava e retoma os jobs; `main` abre o banco
  - Requisitos: R1, R2, R3, R5, R6, R7, R8
  - Arquivos: `internal/translation/{service.go,runner.go,fakes_test.go,persistence_test.go}`, `internal/httpapi/translations.go`, `cmd/legarr/{main.go,persistence_test.go}` e ajuste das chamadas nos testes atuais
  - Teste: `persistence_test.go::TestSubmitStoreFailure` (CA3), `TestResumeOrder` (CA4), `TestInterrupted` (CA6), `TestRevalidatesPath` (CA7), `TestPendingRescan` (CA8), `TestResultStoreFailure`; `httpapi`: `500` no POST e no webhook (CA3); `cmd/legarr`: `TestRestartKeepsJobs` (CA1, CA2), `TestInvalidDatabaseStops` (CA9), nenhum segredo no arquivo do banco
  - Verificar: `just test ./internal/translation ./internal/httpapi ./cmd/legarr`

- [x] **T5** — Encerramento limpo devolve o job à fila
  - Requisitos: R4
  - Arquivos: `internal/translation/{service.go,persistence_test.go}`, `cmd/legarr/{main.go,persistence_test.go}`
  - Teste: `TestShutdownRequeues` (CA5: ordem, sem `failed`, sem interrupção, sem temporário), `TestPortInUseStartsNoJob`
  - Verificar: `just test ./internal/translation ./cmd/legarr`

- [x] **T6** — Núcleo: cancelar, repetir, apagar e listar
  - Requisitos: R10, R11, R12, R13
  - Arquivos: `internal/translation/{service.go,runner.go,output.go,actions_test.go}`
  - Teste: `actions_test.go::TestCancelQueued` (CA14), `TestCancelRunning` (CA15), `TestCancelAfterWrite`, `TestCancelFinished` (CA16), `TestRetry` (CA17, CA18), `TestDelete` (CA19, CA20), `TestListActive` (CA11)
  - Verificar: `just test internal/translation`

- [x] **T7** — `httpapi`: listagem e ações
  - Requisitos: R10, R11, R12, R13, R14
  - Arquivos: `internal/httpapi/{server.go,translations.go,list_test.go,actions_test.go}`
  - Teste: `list_test.go::TestList` (CA11, CA12), `TestListInvalid` (CA13); `actions_test.go::TestCancel`, `TestRetry`, `TestDelete` (CA14–CA20), `TestUnknownID` e `TestUnconfigured` (CA21)
  - Verificar: `just test internal/httpapi`

- [x] **T8** — `httpapi`: recusar outra origem
  - Requisitos: R15
  - Arquivos: `internal/httpapi/{server.go,actions_test.go}`
  - Teste: `actions_test.go::TestCrossOrigin` (CA22: todas as rotas que alteram dados; sem cabeçalhos passa; webhook não é afetado)
  - Verificar: `just test internal/httpapi`

- [x] **T9** — Documentação e smoke test do PR 1
  - Requisitos: R1 (imagem) e definição de pronto
  - Arquivos: `README.md`, `CHANGELOG.md`, `docs/architecture.md`, `docker/smoke-test.sh`
  - Teste: smoke test confere dono e modo `0600` do `legarr.db`
  - Verificar: `just check && just docker-smoke`

## PR 2 — UI de Atividade

- [x] **T10** — Estrutura visual, tema e rotas
  - Requisitos: R16, R22
  - Arquivos: `web/src/{App.tsx,router.ts,theme.css}`, `web/src/layout/*`, `web/tsconfig.json`, testes
  - Teste: `App.test.tsx` (CA23: `/`, `/activity/history` direto, navegação, voltar)
  - Verificar: `just test web/src/App.test.tsx`

- [x] **T11** — Cliente da API e polling
  - Requisitos: R20, R21
  - Arquivos: `web/src/{api.ts,usePolling.ts}`, testes
  - Teste: `usePolling.test.tsx` (CA29; resposta atrasada descartada; erro mantém os dados), `api.test.ts` (`503` com `missing`, resposta que não é JSON)
  - Verificar: `just test web/src/usePolling.test.tsx web/src/api.test.ts`

- [x] **T12** — Tela Fila
  - Requisitos: R17, R21, R22
  - Arquivos: `web/src/activity/{QueuePage,JobTable,Pager,PageState}.tsx`, testes
  - Teste: `QueuePage.test.tsx` (CA24, CA30, paginação, nomes acessíveis)
  - Verificar: `just test web/src/activity/QueuePage.test.tsx`

- [x] **T13** — Formulário Traduzir vídeo
  - Requisitos: R19, R22
  - Arquivos: `web/src/activity/TranslateDialog.tsx`, `web/src/test-setup.ts`, testes
  - Teste: `TranslateDialog.test.tsx` (CA28)
  - Verificar: `just test web/src/activity/TranslateDialog.test.tsx`

- [x] **T14** — Tela Histórico
  - Requisitos: R18, R21, R22
  - Arquivos: `web/src/activity/{HistoryPage.tsx,ConfirmDialog.tsx,reasons.ts}`, testes
  - Teste: `HistoryPage.test.tsx` (CA26, CA27, CA30, página além do fim volta à última), `reasons.test.ts` (CA25)
  - Verificar: `just test web/src/activity/HistoryPage.test.tsx web/src/activity/reasons.test.ts`

- [x] **T15** — Documentação do PR 2 e conferência no navegador
  - Requisitos: definição de pronto
  - Arquivos: `README.md`, `CHANGELOG.md`, `docs/architecture.md`
  - Teste: conferência manual da UI embutida (`just build`), com teclado e recarregando cada rota
  - Verificar: `just check && just build`

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T8: a revisão de segurança levou à checagem do `Host` (R15, CA31) em `internal/httpapi/host.go`, com a variável `LEGARR_ALLOWED_HOSTS`.
- T2: `Open` também recusa um arquivo de 1 a 99 bytes, que o SQLite poderia tratar como vazio e sobrescrever.
- T10: a revisão de segurança levou ao bloqueio de iframe (R15, CA32) em `internal/httpapi/server.go`.
