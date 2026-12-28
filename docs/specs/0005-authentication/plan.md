# 0005 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
Um pacote novo, `internal/auth`, concentra as regras: conta, hash de senha, sessões, API key e limite de tentativas. Ele declara a porta `auth.Store`, implementada por `internal/sqlite` no mesmo `Store` e no mesmo arquivo dos jobs. `internal/httpapi` cuida do que é HTTP: cookie, IP, cabeçalhos de encaminhamento e rotas. `web/` ganha um portão de login em volta das telas atuais.

São dois PRs. O primeiro entrega o backend com as rotas novas, mas ainda sem exigir login. O segundo entrega a UI e, por último, a exigência. Assim a `main` (e a imagem `edge`) nunca fica com uma UI que não consegue entrar.

**Protegido por padrão (R1–R3, R17).** O mapa de rotas de `NewHandler` (`internal/httpapi/server.go:43`) vira uma tabela com um campo `access`, cujo valor zero é o mais restrito: `accessSession`. Os outros são `accessSessionOrKey` (só `/api/translations`) e `accessPublic`. O `/api/` genérico também exige sessão, então uma rota inexistente responde `401` sem login e `404` com ele. A ordem das checagens é `Host` → origem → credencial → handler: o `503` com `missing` só sai depois da credencial. Sem `Options.Auth`, tudo é negado. O webhook e o health ficam fora da tabela, como hoje.

**Senha (R8, R22).** PBKDF2-HMAC-SHA256 da stdlib (`crypto/pbkdf2`), 600 mil iterações, sal de 16 bytes, gravado como `$pbkdf2-sha256$i=600000$<sal>$<hash>`. Os parâmetros vão junto para poderem subir no futuro. No máximo dois hashes rodam ao mesmo tempo, para tentativas em massa não tomarem a CPU. O login sempre calcula o hash e só depois combina o resultado com a comparação do usuário.

**Sessão (R9–R11).** O token vem de `crypto/rand.Text()` (130 bits), e o banco guarda só o SHA-256 dele. Cookie `legarr_session`: `HttpOnly`, `SameSite=Strict`, `Path=/`, `Max-Age` de 30 dias, e `Secure` com TLS ou `X-Forwarded-Proto: https`. Cada requisição lê a sessão no banco, sem cache, então sair vale na hora. O último uso é gravado, e o cookie reenviado, no máximo uma vez por hora, para o polling de 5 s não gerar uma escrita em disco a cada consulta. Sessões vencidas são apagadas no login.

**Corridas.** A conta é uma linha com `CHECK (id = 1)`: o `INSERT` decide quem vence (R6), na mesma transação que cria a sessão e, se não houver, a API key. Toda troca de usuário ou senha gera um hash novo, e gravar uma sessão exige que o hash conferido ainda seja o atual. Assim, um login com a senha antiga que estava em andamento durante a troca não deixa uma sessão viva (R14).

**Limite por IP (R12, R13).** Janela deslizante em memória. A tentativa ocupa a vaga **antes** do hash e a devolve se a senha estiver certa; sem isso, dezenas de pedidos paralelos passariam antes de o primeiro erro ser contado. Guarda até 4096 IPs e descarta o mais antigo. Log: `login failed ip=<IP> reason=<bad_credentials|rate_limited>`.

**Primeiro acesso (R4–R7).** A rota confere o IP da conexão e **todos** os endereços de `X-Forwarded-For`, `X-Real-IP` e `Forwarded` com `net/netip`. Cabeçalho vazio, `for=unknown`, `for=_oculto` ou `Forwarded` sem `for` contam como ilegíveis.

**`reset-auth` (R21).** O comando só cria o arquivo `$LEGARR_CONFIG_DIR/reset-auth.request`, com o servidor parado ou não: um único caminho, sem disputar a trava do banco. Na subida, depois de obter a trava, o legarr apaga conta e sessões em uma transação e remove o arquivo. Se não conseguir removê-lo, não sobe, porque a próxima subida apagaria a conta nova. No `docker exec` o comando roda como root, mas o diretório é do `PUID`, que pode remover o arquivo. O comando sempre avisa que é preciso reiniciar se o legarr estiver rodando.

**UI (R18–R20).**
- **`AuthGate`** consulta `GET /api/auth/status` e mostra primeiro acesso, login ou as telas. O endereço não muda, então entrar já devolve a pessoa à página pedida.
- Um `403` de `Host` desconhecido no estado mostra a orientação sobre `LEGARR_ALLOWED_HOSTS`, no lugar do login.
- Qualquer `401` fora do login faz `api.ts` avisar o portão, que desmonta as telas (e com elas o polling) e consulta o estado de novo.
- **Senha atual errada responde `403`**, e não `401`, para não ser confundida com sessão expirada.
- A API key só é buscada quando a pessoa pede para ver ou copiar.
- **Copiar em HTTP puro:** `navigator.clipboard` não existe fora de HTTPS ou localhost, que é o acesso típico na rede local. O plano B é selecionar o campo e usar `document.execCommand("copy")`.
- `ConfirmDialog` sai de `activity/` para `layout/`, porque passa a ser usado também em Segurança.

## Medições
PBKDF2 da stdlib com Go 1.27.5, em um Ryzen 7 5700X:

| Parâmetros | Normal | Com `GODEBUG=cpu.avx2=off` |
|---|---|---|
| SHA-256, 600 mil iterações | 78 ms | 284 ms |
| SHA-512, 210 mil iterações | 80 ms | 130 ms |

Em um servidor ARM modesto o login pode levar mais, o que não foi medido. Só o login, a criação e a troca de conta pagam esse custo.

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| argon2id (`golang.org/x/crypto`) | Resiste melhor a GPU, mas é uma dependência nova. O hash só é atacado por quem já leu o banco, onde a API key está legível. O formato gravado permite trocar depois. |
| Token assinado (JWT), sem tabela | Sair e trocar a senha precisam invalidar sessões no servidor. |
| Cache de sessões em memória | Uma leitura por chave primária no SQLite local é barata, e o cache teria de ser invalidado. |
| `reset-auth` abrir o banco quando parado | Dois caminhos para testar, e um banco criado como root se o diretório estiver vazio. |
| Rota ou sinal para resetar com o servidor rodando | Mais superfície de ataque para algo raro. |
| Exigir login já no primeiro PR | A UI da `main` pararia de funcionar até o segundo. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `internal/auth/` (novo) | `Service`, porta `Store`, hash, limite por IP, pedido de reset | R4, R6, R8, R9, R11, R12, R14–R16, R21, R22 |
| `internal/sqlite/migrations/0002_auth.sql`, `auth.go` | tabelas `account`, `sessions` e `api_key`; porta `auth.Store` | R6, R9, R11, R14–R16, R22, R23 |
| `internal/httpapi/{server,auth,clientip}.go` | tabela de rotas com `access`, rotas `/api/auth/*`, cookie, checagem de IP | R1–R5, R8, R10–R17 |
| `cmd/legarr/{main,resetauth}.go` | montar o serviço, consumir o pedido, aviso sem conta, subcomando | R7, R21 |
| `web/src/api.ts`, `web/src/auth/` (novo) | cliente, `AuthGate`, telas de primeiro acesso e login | R4, R5, R12, R18, R20 |
| `web/src/settings/` (novo), `web/src/layout/` | Segurança, menu Configurações, Sair | R11, R14, R16, R19, R20 |
| `docker/smoke-test.sh` | `reset-auth` por `docker exec` com `PUID` 1234 | R21 |
| `README.md`, `CHANGELOG.md`, `docs/architecture.md` | API key nos exemplos, atualização, fail2ban, recuperação | — |

## Contratos alterados
**Rotas novas**, em JSON, com `Cache-Control: no-store`:

| Rota | Acesso | Sucesso | Erros próprios |
|---|---|---|---|
| `GET /api/auth/status` | livre | `200 {"state": "setup"\|"login"\|"authenticated", "username"?}` (o usuário só com sessão) | — |
| `POST /api/auth/setup` `{username, password}` | livre, rede local | `201` + cookie | `400`, `403`, `409` |
| `POST /api/auth/login` `{username, password}` | livre | `200` + cookie | `401`, `429` + `Retry-After` |
| `POST /api/auth/logout` | sessão | `204` | — |
| `POST /api/auth/logout-all` | sessão | `204` | — |
| `PUT /api/auth/account` `{current_password, username?, password?}` | sessão | `200` | `400`, `403` (senha atual), `429` |
| `GET /api/auth/api-key` | sessão | `200 {"api_key"}` | — |
| `POST /api/auth/api-key/renew` | sessão | `200 {"api_key"}` | — |

Corpo inválido: `400`; acima de 8 KiB: `413`; sem `Content-Type: application/json`: `415`.

- **Incompatível:** `/api/translations` passa a exigir sessão ou `X-Api-Key`. Uma rota inexistente em `/api/` passa de `404` a `401` sem login.
- **CLI:** `legarr reset-auth` (`0` ou `1`). **Disco:** `reset-auth.request`, temporário.
- **Banco:** esquema 1 → 2, só com tabelas novas.
- **Log:** a linha `login failed` vira contrato documentado.

## Estratégia de teste
| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R4, R6, R8, R9, R11, R12, R14–R16 / CA7, CA9, CA11, CA12, CA14, CA15, CA17, CA18 | regras, com relógio falso, hash barato e SQLite real | `internal/auth/*_test.go` |
| R22, R23 / CA26 (arquivo), CA27 | adapter e migração a partir de um banco na versão 1 | `internal/sqlite/auth_test.go` |
| R1–R3, R5, R10, R13, R17 / CA1–CA6, CA8, CA13, CA16, CA19 | HTTP, percorrendo a própria tabela de rotas | `internal/httpapi/{auth,access,clientip}_test.go` |
| R7, R21, R22 / CA10, CA24–CA26 | app montado, com reinício | `cmd/legarr/auth_test.go` |
| R21 / CA25 (Docker) | smoke test | `docker/smoke-test.sh` |
| R4, R5, R12, R18–R20 / CA20–CA23 | Testing Library | `web/src/auth/*.test.tsx`, `web/src/settings/*.test.tsx` |

O CA1 e o CA19 iteram a tabela de rotas, e um teste falha se uma rota nova for pública sem estar na lista esperada. Os testes atuais de `/api/translations` mantêm as asserções e só passam a enviar uma credencial. O custo real do hash é conferido por um teste do número de iterações, e não por tempo.

## Riscos e mitigação
- **Validade com folga de 1 hora.** Como o último uso é gravado no máximo a cada hora, uma sessão pode expirar até 1 hora antes dos 30 dias. Atende ao CA12.
- **Falha ao gravar a renovação.** A sessão já foi conferida, então o pedido segue, com erro no log. Só uma falha de *leitura* responde `500`. Com o disco cheio, a UI continua acessível.
- **Tailscale e CGNAT (`100.64.0.0/10`)** não são "rede privada" no R5. Quem acessa por ali recebe `403` no primeiro acesso e precisa usar a rede local. Vai no README.
- **NAT do Docker.** Em algumas instalações (rootless, `docker-proxy`), um acesso externo chega com o IP do gateway e parece local. É o risco já aceito na spec; o README recomenda criar a conta antes de expor a porta.
- **Cookies não separam portas.** Outro serviço no mesmo IP recebe o cookie do legarr, como já ocorre entre as *arr. O README cita.
- **Mesmo nome em HTTP e HTTPS.** Depois de um login por HTTPS, o navegador recusa trocar o cookie `Secure` por HTTP puro no mesmo nome. O README recomenda um só endereço.
- **Proxy reverso.** O limite e o log usam o IP da conexão, que é o do proxy. Quem erra a senha de fora pode impedir novos logins por ele (o acesso direto pela rede local tem outro limite), e um fail2ban lendo o log do legarr baniria o próprio proxy. O README orienta a ler o log do proxy (`401` e `429` em `POST /api/auth/login`). Proxies confiáveis (`LEGARR_TRUSTED_PROXIES`) ficam para uma spec futura.
- **IPv6.** Quem controla um bloco inteiro escapa do limite trocando de IP. A trava de dois hashes simultâneos limita o ritmo.

## Rollback
O esquema 2 impede que uma versão anterior suba (ADR 0008): é preciso restaurar o backup do `/config` feito antes de atualizar. O `CHANGELOG.md` vai pedir esse backup. Na `main`, reverter o commit da T13 desliga a exigência sem mexer no banco.

## Decisões que viram ADR
- → ADR 0009: PBKDF2 da stdlib, sessões no banco com token em hash, API key legível e `reset-auth` por arquivo de pedido.
