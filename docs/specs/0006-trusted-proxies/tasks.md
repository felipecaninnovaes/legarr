# 0006 — Tarefas

Cada tarefa: um commit, `just check` verde ao terminar, um teste que a prova. Tudo em um PR.

- [x] **T1** — `auth`: contar o limite por `/64` em IPv6
  - Requisitos: R7
  - Arquivos: `internal/auth/{limiter.go,limiter_test.go}`
  - Teste: `limiter_test.go::TestLimiterBlocks` (CA8 e CA9 no limitador: mesmo `/64`, `/64` vizinho, IPv4 mapeado, devolução da vaga por outro endereço do bloco); `TestLimiterMemory` com um bloco por tentativa
  - Verificar: `just test internal/auth`

- [x] **T2** — `httpapi`: lista de proxies confiáveis e IP do cliente
  - Requisitos: R1, R2, R3, R4, R5
  - Arquivos: `internal/httpapi/{clientip.go,clientip_test.go}`
  - Teste: `TestParseTrustedProxies` (CA1, CA2; bits de host, itens vazios e repetidos, zona, blocos mapeados), `TestClientIP` (CA3–CA5; zona, conexão desconhecida); `TestFromLocalNetwork` sem alteração
  - Verificar: `just test internal/httpapi`

- [x] **T3** — `httpapi`: usar o IP do cliente no limite, no log e no primeiro acesso
  - Requisitos: R6, R7, R8, R9
  - Arquivos: `internal/httpapi/{server.go,auth.go,auth_test.go}`
  - Teste: `TestLoginLimitByClient` (CA6, inclusive na troca de senha; CA7, CA8, CA9), `TestLoginFailureClientIP` (CA10), `TestSetupBehindTrustedProxy` (CA11, CA12)
  - Verificar: `just test internal/httpapi`

- [x] **T4** — `httpapi`: avisar uma vez sobre um `X-Forwarded-For` ignorado
  - Requisitos: R10
  - Arquivos: `internal/httpapi/{auth.go,auth_test.go}`
  - Teste: `TestUntrustedProxyWarning` (CA13; também sem aviso de proxy confiável, sem o cabeçalho e com conexão desconhecida)
  - Verificar: `just test internal/httpapi`

- [x] **T5** — `main`: ler `LEGARR_TRUSTED_PROXIES` e recusar valor inválido
  - Requisitos: R1, R2
  - Arquivos: `cmd/legarr/{main.go,main_test.go}`
  - Teste: `TestTrustedProxies` (a variável chega ao handler, com e sem configuração), `TestInvalidTrustedProxies` (CA2: `serve` devolve erro com a variável e o item, nada é criado, o `reset-auth` pendente continua, e `resetAuth` funciona)
  - Verificar: `just test cmd/legarr`

- [x] **T6** — Documentação
  - Requisitos: R11
  - Arquivos: `README.md` (a variável, o IP ou a sub-rede do proxy no Docker com `docker network inspect`, blocos amplos, gateway, como conferir, fail2ban com o IP do cliente), `.env.example`, `CHANGELOG.md`, `docs/architecture.md` (login, primeiro acesso, variáveis), `docs/specs/0005-authentication/spec.md` (histórico: R12 e R13 substituídos em parte)
  - Teste: conferência manual com `just build` e um nginx real na frente: IP no log, limite separado por cliente e aviso sem a variável
  - Verificar: `just check && just build`

## Notas de desvio
<!-- T#: o que mudou em relação ao plano e por quê -->
- T6: conferido com um nginx real na mesma máquina, com IPs de loopback como clientes. Rede Docker com IP fixo e fail2ban reais ficaram sem conferência.
