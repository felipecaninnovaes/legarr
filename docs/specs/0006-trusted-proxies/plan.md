# 0006 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
Dois pontos mudam, e cada um fica onde o assunto já mora. `internal/httpapi` decide **quem é o cliente**, porque é ele que vê a conexão e os cabeçalhos. `internal/auth` decide **como agrupar** esse IP no limite. O contrato entre os dois não muda: `Login` e `ChangeAccount` continuam recebendo um `netip.Addr`, agora o do cliente.

**Lista de proxies (R1, R2).** Um tipo novo em `internal/httpapi/clientip.go`, `TrustedProxies` (uma lista de `netip.Prefix`), criado por `ParseTrustedProxies(string)`. Um IP sozinho vira `/32` ou `/128`. Blocos IPv4 mapeados em IPv6 (`::ffff:10.1.0.0/112`) viram o bloco IPv4 equivalente antes da checagem do `/0`; assim `::ffff:0:0/96`, que é todo o IPv4, também é recusado. Um bloco mapeado menor que `/96` é inválido.

**Leitura na subida.** `newApp` lê a variável antes de tudo, inclusive do `config.yaml`. Um valor inválido impede a subida sem criar arquivos, abrir o banco nem consumir um `reset-auth` pendente. Como em `LEGARR_ALLOWED_HOSTS` (`cmd/legarr/main.go:149`), só o servidor lê a variável, então `healthcheck` e `reset-auth` não são afetados.

**IP do cliente (R3–R5).** `TrustedProxies.clientIP(r)` parte de `remoteIP` (`clientip.go:12`), que não muda. Se a conexão não é de um proxy confiável, devolve o IP dela. Senão, percorre os cabeçalhos `X-Forwarded-For` do último para o primeiro e, em cada um, os itens da direita para a esquerda. Para no primeiro que não é confiável. Um item ilegível no caminho devolve o IP da conexão. A leitura de um item sai de `isLocalNode` para `parseNode`, usada pelos dois: aceita porta, colchetes e aspas, e descarta a zona e o mapeamento IPv4.

**Limite por bloco (R6, R7).** `limiter.take` e `giveBack` (`internal/auth/limiter.go:32`) convertem o IP em chave: IPv6 vira o início do `/64`, e IPv4 fica como está. A conversão fica só no limitador, então o log recebe o IP completo (R8) sem mudança em `service.go`.

**Primeiro acesso (R9).** `fromLocalNetwork` continua igual e continua exigindo que **todos** os endereços sejam locais. Antes dela, `setup` recusa a conexão de um proxy confiável sem `X-Forwarded-For`. A resposta usa a mensagem atual de `403`, cuja orientação na UI (abrir pelo IP do servidor) também resolve este caso. Por isso `web/` não muda.

**Aviso (R10).** `login` registra o aviso depois de ler o corpo e antes de conferir a senha, então ele sai mesmo com `429`. Um `sync.Once` por handler garante um só por subida. Usa `slog` direto, como os erros de `auth.go:138`. O texto não contém `login failed`, para não casar com o filtro do fail2ban. Se o IP da conexão é desconhecido, não há aviso, porque não haveria o que sugerir.

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| Middleware que reescreve `r.RemoteAddr` | O R9 e o aviso precisam do IP da conexão, e `fromLocalNetwork` passaria a confiar no cabeçalho para liberar o acesso. |
| Agrupar por `/64` em `httpapi` | O log mostraria o bloco, e não o IP (R8), ou a porta `Auth` teria de receber dois valores. |
| Pegar o item mais à esquerda do `X-Forwarded-For` | É o que o cliente pode forjar. |
| Chave no `config.yaml` | A spec proíbe, e `LEGARR_ALLOWED_HOSTS` já é só variável. |
| Mensagem de `403` própria para o R9 | Exigiria texto novo na UI para a mesma orientação. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `internal/auth/limiter.go` | chave por `/64` em IPv6 | R7 |
| `internal/httpapi/clientip.go` | `TrustedProxies`, `ParseTrustedProxies`, `clientIP`, `parseNode` | R1–R5 |
| `internal/httpapi/server.go` | `Options.TrustedProxies`, repassado ao `authHandler` | R6 |
| `internal/httpapi/auth.go` | IP do cliente em `login` e `changeAccount`, recusa em `setup`, aviso | R6, R8–R10 |
| `cmd/legarr/main.go` | ler e validar a variável, nos dois `Options` (configurado ou não) | R1, R2 |
| `README.md`, `.env.example`, `CHANGELOG.md`, `docs/architecture.md`, spec 0005 | documentação | R11 |

## Contratos alterados
- **Variável nova:** `LEGARR_TRUSTED_PROXIES`, opcional. Sem ela, só mudam a contagem por `/64` e o aviso.
- **Log:** a linha `login failed` mantém o formato. Com a variável, `ip=` traz o cliente, e não o proxy.
- **HTTP:** mesmas rotas, códigos e mensagens. `POST /api/auth/setup` ganha um caso de `403`.
- **Interno:** a porta `httpapi.Auth` e o banco não mudam. Não há migração.

## Estratégia de teste
| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R1, R2 / CA1, CA2 | unitário, em tabela | `internal/httpapi/clientip_test.go` |
| R2 / CA2 (subida) | `serve` com valor inválido: erro, nada criado e `reset-auth` pendente intacto | `cmd/legarr/main_test.go` |
| R1 (ligação) | app montado com a variável, configurado e não configurado | `cmd/legarr/main_test.go` |
| R3–R5 / CA3–CA5 | unitário, em tabela | `internal/httpapi/clientip_test.go` |
| R6, R8 / CA6, CA7, CA10 | HTTP com o serviço real | `internal/httpapi/auth_test.go` |
| R7 / CA8, CA9 | unitário no limitador, e HTTP com conexão direta e por proxy | `internal/auth/limiter_test.go`, `internal/httpapi/auth_test.go` |
| R9 / CA11, CA12 | HTTP; `TestFromLocalNetwork` fica sem alteração, como prova do CA12 | `internal/httpapi/auth_test.go` |
| R10 / CA13 | HTTP, capturando o log padrão | `internal/httpapi/auth_test.go` |
| R11 | revisão do PR | — |

O `TestLimiterMemory` atual gera endereços vizinhos, que passariam a ser um único `/64`: ele continuaria verde sem testar nada. Passa a usar um bloco por tentativa.

## Riscos e mitigação
- **Bloco amplo demais.** Quem está nele forja o próprio IP. O `/0` é recusado; o resto depende da documentação.
- **Gateway do Docker declarado como proxy.** Além do risco já descrito na spec, o acesso direto que chega por ele, sem o cabeçalho, deixa de poder criar a conta (R9). O README recomenda não declarar o gateway.
- **Proxy que não envia `X-Forwarded-For`.** O limite volta a ser o do proxy, como hoje, sem aviso (o R10 só cobre o cabeçalho presente). O README mostra como conferir pela linha `login failed`.
- **IP do proxy muda ao recriar o container.** Ele deixa de ser confiável, e o aviso do R10 aparece. O README sugere a sub-rede de uma rede só do proxy e do legarr, ou um IP fixo.
- **fail2ban.** Banir o IP do cliente no firewall só funciona se as conexões dele chegam direto a essa máquina. Com uma CDN na frente, não funciona. Vai no README.

## Rollback
Remover a variável volta ao IP da conexão. Voltar à versão anterior não exige nada: não há mudança no banco nem no `config.yaml`, e a variável é ignorada.

## Decisões que viram ADR
Nenhuma. A variável é opcional e removível, segue o padrão de `LEGARR_ALLOWED_HOSTS`, e as regras de confiança já estão na spec.
