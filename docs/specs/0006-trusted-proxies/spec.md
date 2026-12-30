# 0006 — Proxies confiáveis e limite de tentativas por bloco IPv6

- **Status:** implementada
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-28
- **ADRs relacionados:** [0004](../../adr/0004-config-file-yaml.md), [0009](../../adr/0009-credentials-and-sessions.md)

## Contexto e problema
O limite de senhas erradas e o log de falhas da [spec 0005](../0005-authentication/spec.md) usam o IP da conexão. Isso deixa dois problemas, aceitos na época e adiados para uma spec própria:

- **Atrás de um proxy reverso**, todos os clientes têm o IP do proxy. Quem erra a senha de fora bloqueia novos logins de todos que passam por ele, inclusive os do dono, e o fail2ban não consegue usar o log do legarr.
- **Em IPv6**, um cliente costuma ter um bloco `/64` inteiro. Trocando de endereço a cada tentativa, ele escapa do limite.

Os cabeçalhos de encaminhamento podem ser forjados, então o legarr só pode acreditar neles quando a conexão vem de um proxy que a pessoa declarou.

## Objetivos
- Atrás de um proxy declarado, cada cliente tem o próprio limite, e o log mostra o IP dele.
- Trocar de endereço dentro de um `/64` não escapa do limite.
- Quem não configura nada não perde nenhuma proteção.

## Fora de escopo
- Outros cabeçalhos como fonte do IP real (`Forwarded`, `X-Real-IP`, `CF-Connecting-IP`) e a escolha do cabeçalho.
- Nomes de host e atalhos como `private` na lista de proxies.
- Listas prontas de IPs de CDNs.
- Limite por blocos IPv6 maiores que `/64` ou por blocos IPv4.
- Mudar o número de tentativas ou a janela, ou torná-los configuráveis.
- Dispensar o login para a rede local ou para um proxy com autenticação.
- Limite de tentativas no webhook ou na API key.
- PROXY protocol.

## Requisitos

### Proxies confiáveis
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | `LEGARR_TRUSTED_PROXIES` recebe IPs e blocos CIDR, IPv4 e IPv6, separados por vírgula ou espaço. Vazia ou ausente, nenhum proxy é confiável. | obrigatório |
| R2 | Com um item inválido, o servidor não sobe: termina com código ≠ 0 e um erro que cita a variável e o item. Um bloco `/0` é inválido, porque confiaria em qualquer origem. | obrigatório |
| R3 | Quando a conexão vem de um proxy confiável, o IP do cliente sai do `X-Forwarded-For`, lido da direita para a esquerda: é o primeiro endereço que não é de um proxy confiável. Se todos forem confiáveis, é o mais à esquerda. | obrigatório |
| R4 | Quando a conexão não vem de um proxy confiável, o IP do cliente é o da conexão, e o `X-Forwarded-For` é ignorado. | obrigatório |
| R5 | Se o cabeçalho falta, ou se a leitura do R3 encontra um item ilegível antes de chegar ao cliente, o IP do cliente é o da conexão. | obrigatório |

### Uso do IP do cliente
| ID | Requisito | Prioridade |
|---|---|---|
| R6 | O limite de senhas erradas, no login e na troca de usuário ou senha, conta pelo IP do cliente. | obrigatório |
| R7 | Em IPv6, o limite conta por bloco `/64`, com ou sem proxy. Em IPv4, inclusive mapeado em IPv6, conta por endereço. | obrigatório |
| R8 | A linha `login failed` traz em `ip=` o IP completo do cliente, e não o bloco, no mesmo formato de hoje. | obrigatório |
| R9 | A criação da conta mantém todas as recusas da 0005. Além delas, é recusada com `403` quando a conexão vem de um proxy confiável sem `X-Forwarded-For`. | obrigatório |

### Diagnóstico e documentação
| ID | Requisito | Prioridade |
|---|---|---|
| R10 | Na primeira tentativa de login com `X-Forwarded-For` vinda de um IP que não é confiável, o log traz um aviso com o IP da conexão e o nome da variável, dizendo para incluí-lo só se for mesmo o proxy da pessoa. O aviso sai no máximo uma vez por subida e não contém o valor do cabeçalho. | obrigatório |
| R11 | O README e o `.env.example` explicam a variável, como achar o IP ou a sub-rede do proxy no Docker, o risco de confiar em blocos amplos e o uso do fail2ban com o IP do cliente. | obrigatório |

## Critérios de aceite

**Configuração**
- **CA1 (R1)** — Dado `LEGARR_TRUSTED_PROXIES="172.18.0.5, 10.1.0.0/16 fd00::/8"`, então conexões de `172.18.0.5`, `10.1.2.3`, `::ffff:10.1.2.3` e `fd00::2` são de proxies confiáveis, e as de `172.18.0.6` e `10.2.0.1` não são.
- **CA2 (R2)** — Dado um item `traefik`, `10.0.0.0/33`, `0.0.0.0/0` ou `::/0`, quando o servidor sobe, então termina com erro que cita `LEGARR_TRUSTED_PROXIES` e o item.

**IP do cliente** (proxies confiáveis: `10.1.0.0/16`)
- **CA3 (R3)** — Dada uma conexão de `10.1.0.2`, então o IP do cliente é o da tabela:

  | `X-Forwarded-For` | IP do cliente |
  |---|---|
  | `203.0.113.5` | `203.0.113.5` |
  | `198.51.100.9, 203.0.113.5` (o primeiro é forjado) | `203.0.113.5` |
  | `203.0.113.5, 10.1.0.3` | `203.0.113.5` |
  | `198.51.100.9` e `203.0.113.5`, em dois cabeçalhos | `203.0.113.5` |
  | `10.1.0.4, 10.1.0.3` | `10.1.0.4` |
  | `203.0.113.5:4711` | `203.0.113.5` |
  | `[2001:db8::1]:4711` | `2001:db8::1` |

- **CA4 (R4)** — Dada uma conexão de `192.168.0.10`, ou de qualquer IP com a variável vazia, quando envia `X-Forwarded-For: 203.0.113.5`, então o IP do cliente é o da conexão.
- **CA5 (R5)** — Dada uma conexão de `10.1.0.2` sem `X-Forwarded-For`, ou com `unknown`, vazio ou `203.0.113.5, unknown`, então o IP do cliente é `10.1.0.2`. Com `unknown, 203.0.113.5`, é `203.0.113.5`.

**Limite e log**
- **CA6 (R6)** — Dadas 5 senhas erradas de `203.0.113.5` por um proxy confiável, quando ele tenta de novo, então recebe `429` com `Retry-After`, e `203.0.113.6`, pelo mesmo proxy, entra normalmente. Vale também para a senha atual errada na troca de senha.
- **CA7 (R4, R6)** — Dada uma conexão de um IP que não é confiável, quando ela muda o `X-Forwarded-For` a cada tentativa, então recebe `429` na sexta.
- **CA8 (R7)** — Dadas 5 senhas erradas de endereços diferentes de `2001:db8:0:1::/64`, então outro endereço desse bloco recebe `429`, e um de `2001:db8:0:2::/64` entra normalmente. O resultado é o mesmo com conexão direta e por proxy confiável.
- **CA9 (R7)** — Dadas 5 senhas erradas de `::ffff:203.0.113.5`, então `203.0.113.5` recebe `429` e `203.0.113.6` entra normalmente.
- **CA10 (R8)** — Dada uma falha de `2001:db8:0:1::7` por um proxy confiável, então o log tem `login failed ip=2001:db8:0:1::7 reason=bad_credentials`, sem o usuário nem a senha.

**Primeiro acesso**
- **CA11 (R9)** — Dada uma conexão de um proxy confiável em IP privado, quando tenta criar a conta sem `X-Forwarded-For`, então responde `403`. Com `X-Forwarded-For: 192.168.0.20`, então é aceita. Com um IP público em qualquer posição, ou em `X-Real-IP` ou `Forwarded`, então responde `403`.
- **CA12 (R9)** — Com a variável vazia, os casos do CA8 da 0005 têm o mesmo resultado de antes.

**Diagnóstico**
- **CA13 (R10)** — Dadas três tentativas de login com `X-Forwarded-For` vindas de um IP que não é confiável, então o log tem um só aviso, com o IP da conexão e `LEGARR_TRUSTED_PROXIES`, e sem o valor do cabeçalho. De um proxy confiável, ou sem o cabeçalho, não há aviso.

O R11 é conferido na revisão do PR.

## Casos de borda e erros
- **Bloco com bits de host** (`172.18.0.5/16`): vale como o bloco inteiro (`172.18.0.0/16`).
- **Itens vazios ou repetidos** na variável: ignorados.
- **IP da conexão desconhecido:** nunca é confiável, e o cabeçalho é ignorado.
- **IPv6 com zona** (`fe80::1%eth0`) na conexão ou no cabeçalho: a zona é ignorada. Na variável, é inválida.
- **Cabeçalho muito longo:** a leitura para no cliente encontrado, e o limite de tamanho dos cabeçalhos do servidor continua valendo.
- **`legarr healthcheck` e `legarr reset-auth`** não leem a variável: um valor inválido não impede a recuperação da conta.
- **Memória do limite:** continua limitada, com blocos no lugar de endereços IPv6.

## Invariantes (o que não pode mudar)
- Com a variável vazia, só mudam a contagem por `/64` em IPv6 (R7) e o aviso do R10.
- 5 tentativas por minuto, `429` com `Retry-After` e o formato da linha `login failed`.
- O cookie recebe `Secure` com `X-Forwarded-Proto: https` de qualquer origem (R10 da 0005).
- `LEGARR_ALLOWED_HOSTS` e as checagens de `Host`, origem e iframe.
- Autenticação e respostas do webhook, `GET /api/health` e `/api/translations`.
- O `config.yaml` não ganha chaves, e o banco não muda.

## Restrições
- **Substitui parte da 0005:** o R12 e o R13 de lá passam a usar o IP do cliente definido aqui.
- **Risco de um bloco amplo demais:** quem está em um IP declarado como proxy pode forjar o próprio IP e escapar do limite. A documentação recomenda o IP do proxy ou a sub-rede só dele.
- **NAT do Docker:** se ele troca a origem das conexões pelo gateway da rede, confiar nesse gateway é confiar em todos que chegam por ele. A documentação avisa.
- **Risco aceito em IPv6:** quem recebe um `/56` ou `/48` ainda tem vários `/64` para usar. No sentido oposto, clientes diferentes no mesmo `/64` dividem o limite.
- **Aviso do R10:** qualquer cliente que envie o cabeçalho pode provocá-lo. Por isso ele não recomenda confiar no IP sem conferir.
- Só a stdlib (`net/netip`), sem dependência nova.

## Questões em aberto
Nenhuma.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-28 | Criação e aprovação | Entrevista `/spec` |
| 2026-12-30 | Status → implementada | PR #18 mergeado, com CI verde na `main` |
