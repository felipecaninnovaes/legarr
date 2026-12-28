# 0005 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova.

## PR 1 — Backend, ainda sem exigir login

- [x] **T1** — ADR 0009 (credenciais, sessões e recuperação) e questões em aberto da spec resolvidas
  - Requisitos: R8, R9, R15, R21, R22 (pré-requisito)
  - Arquivos: `docs/adr/0009-credentials-and-sessions.md`, `docs/adr/README.md`, `docs/specs/0005-authentication/spec.md`
  - Teste: nenhum novo (docs)
  - Verificar: `just check`

- [x] **T2** — `auth`: hash de senha e limite por IP
  - Requisitos: R8, R12, R22
  - Arquivos: `internal/auth/{password.go,limiter.go}`, testes
  - Teste: `password_test.go::TestHash` (sal diferente, formato, 600 mil iterações, hash corrompido é erro); `limiter_test.go::TestLimiter` (CA15), `TestLimiterParallel`, `TestLimiterMemory`
  - Verificar: `just test internal/auth`

- [x] **T3** — `sqlite`: migração 0002 e porta `auth.Store`
  - Requisitos: R6, R9, R11, R14, R15, R16, R22, R23
  - Arquivos: `internal/auth/store.go` (porta e tipos), `internal/sqlite/{migrations/0002_auth.sql,auth.go,auth_test.go}`
  - Teste: `auth_test.go::TestMigrateFromJobs` (CA27), `TestOneAccount`, `TestSessionNeedsCurrentPassword`, `TestResetKeepsKeyAndJobs`
  - Verificar: `just test internal/sqlite`

- [x] **T4** — `auth.Service`: criar conta, entrar, sair, trocar conta e API key
  - Requisitos: R4, R6, R8, R9, R11, R12, R14, R15, R16
  - Arquivos: `internal/auth/{service.go,service_test.go}`
  - Teste: `TestSetupInvalid` (CA7), `TestSetupRace` (CA9), `TestLoginSameCost` (CA11), `TestSessionExpiry` (CA12), `TestLogout` (CA14), `TestLoginLimit` (CA15), `TestChangeAccount` (CA17), `TestChangeDuringLogin`, `TestRenewKey` (CA18), `TestStoreFailure`
  - Verificar: `just test internal/auth`

- [x] **T5** — `httpapi`: tabela de rotas com `access` e rotas `/api/auth/*`
  - Requisitos: R2, R3, R4, R5, R8, R10, R11, R12, R13, R14, R16, R17
  - Arquivos: `internal/httpapi/{server.go,auth.go,clientip.go}`, testes. `/api/translations` fica `accessPublic` até a T13
  - Teste: `auth_test.go::TestSetup` (CA6, CA7), `TestAuthOrigin` (CA5), `TestCookie` (CA13), `TestLoginFailureLog` (CA16), `TestLoginLimit` (CA15, com `X-Forwarded-For`), `TestKeyCannotManageAccount` (CA19), `TestAuthInvalidBody`; `clientip_test.go::TestLocalClient` (CA8)
  - Verificar: `just test internal/httpapi`

- [x] **T6** — `main`: montar a autenticação, avisar sem conta e `legarr reset-auth`
  - Requisitos: R7, R9, R21, R22
  - Arquivos: `internal/auth/reset.go`, `cmd/legarr/{main.go,resetauth.go,auth_test.go}`
  - Teste: `TestNoAccountWarning` (CA10), `TestSessionSurvivesRestart` (CA12), `TestResetAuth` (CA24, CA25: servidor rodando, segundo reinício, repetido, sem conta), `TestResetAuthWithoutPermission`, `TestResetRequestNotRemoved`, `TestAuthSecretsNeverLeak` (CA26)
  - Verificar: `just test cmd/legarr`

- [x] **T7** — Smoke test da imagem e arquitetura do PR 1
  - Requisitos: R2, R21
  - Arquivos: `docker/smoke-test.sh`, `docs/architecture.md`
  - Teste: smoke test cria a conta, roda `docker exec … legarr reset-auth` com `PUID=1234`, reinicia e confere `"state":"setup"` (CA25) e o healthcheck (CA4)
  - Verificar: `just check && just docker-smoke`

## PR 2 — UI e exigência do login

- [x] **T8** — Cliente da API: rotas de autenticação, aviso de `401` e `Retry-After`
  - Requisitos: R12, R18, R20
  - Arquivos: `web/src/{api.ts,fakeApi.ts}`, `web/src/activity/messages.ts` → `web/src/messages.ts`, testes
  - Teste: `api.test.ts` (`401` avisa, exceto no login; espera do `429`), textos em pt-BR das mensagens novas
  - Verificar: `just test web/src/api.test.ts`

- [x] **T9** — `AuthGate`, tela de login e Sair
  - Requisitos: R11, R18, R19 (Sair), R20
  - Arquivos: `web/src/auth/{AuthGate,LoginPage}.tsx`, `web/src/{App.tsx,layout/Layout.tsx}`, testes
  - Teste: `AuthGate.test.tsx` (CA21, CA23 Sair; servidor fora do ar oferece tentar de novo; `403` de `Host` desconhecido orienta sobre `LEGARR_ALLOWED_HOSTS`), `LoginPage.test.tsx` (CA22, `autocomplete`)
  - Verificar: `just test web/src/auth/AuthGate.test.tsx web/src/auth/LoginPage.test.tsx web/src/App.test.tsx`

- [x] **T10** — Tela de primeiro acesso
  - Requisitos: R4, R5, R20
  - Arquivos: `web/src/auth/SetupPage.tsx`, teste
  - Teste: `SetupPage.test.tsx` (CA20; `409` leva ao login)
  - Verificar: `just test web/src/auth/SetupPage.test.tsx`

- [x] **T11** — Configurações → Segurança: usuário e senha
  - Requisitos: R14, R19, R20
  - Arquivos: `web/src/settings/{SecurityPage,AccountForm}.tsx`, `web/src/{App.tsx,layout/Layout.tsx}`, testes
  - Teste: `AccountForm.test.tsx` (senha atual errada não leva ao login, confirmação diferente não envia, sucesso anunciado), `App.test.tsx` (rota e menu)
  - Verificar: `just test web/src/settings/AccountForm.test.tsx web/src/App.test.tsx`

- [x] **T12** — Segurança: API key e Sair de todos os dispositivos
  - Requisitos: R11, R16, R19, R20
  - Arquivos: `web/src/settings/{ApiKey,Sessions}.tsx`, `web/src/activity/ConfirmDialog.tsx` → `web/src/layout/`, testes
  - Teste: `ApiKey.test.tsx`, `Sessions.test.tsx` (CA23; cópia com e sem `navigator.clipboard`)
  - Verificar: `just test web/src/settings/ApiKey.test.tsx web/src/settings/Sessions.test.tsx`

- [x] **T13** — Exigir credencial em `/api/translations` e proteger `/api/` por padrão
  - Requisitos: R1, R2, R15, R17
  - Arquivos: `internal/httpapi/{server.go,access_test.go}`, credencial nos testes atuais de `internal/httpapi` e `cmd/legarr`
  - Teste: `access_test.go::TestRequiresCredential` (CA1), `TestUnconfiguredHidesMissing` (CA2), `TestAPIKey` (CA3), `TestPublicRoutes` (CA4: lista fechada), `TestEitherCredential`, `TestStoreFailureDenies`; `cmd/legarr`: webhook sem conta traduz até o fim (CA10)
  - Verificar: `just test ./internal/httpapi ./cmd/legarr`

- [x] **T14** — Documentação e conferência no navegador
  - Requisitos: definição de pronto
  - Arquivos: `README.md` (primeiro acesso, API key no `curl`, HTTPS, fail2ban, `reset-auth`, backup; seção "Atrás de um proxy reverso" com `LEGARR_ALLOWED_HOSTS`, `Host`, `X-Forwarded-Proto`, `X-Forwarded-For`, `X-Api-Key`, um exemplo e o aviso de que o fail2ban deve ler o log do proxy), `CHANGELOG.md` (mudança incompatível), `docs/architecture.md`
  - Teste: conferência manual com `just build`: teclado, gerenciador de senhas, cópia da chave em HTTP por IP da rede, proxy HTTPS
  - Verificar: `just check && just build && just docker-smoke`

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T5: `Cache-Control: no-store` vale para toda resposta JSON, e não só para `/api/auth`, porque sai de `writeJSON`.
- T9 e T10: um commit só, porque o `AuthGate` importa as duas telas.
- T11 e T12: um commit só, porque as três partes formam a tela Segurança.
- T14: conferido em um Chromium real, por HTTP no IP da rede (teclado, cópia da chave, tela estreita). Gerenciador de senhas e proxy HTTPS reais ficaram sem conferência manual.
- Revisão: um `401` em `GET /api/auth/status` (proxy com login próprio) não reconsulta mais o estado, e o login aberto percebe o `reset-auth`. O limite por `/64` em IPv6 fica para a spec de proxies confiáveis, porque muda o R12.
