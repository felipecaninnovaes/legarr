# 0005 — Autenticação da UI e da API

- **Status:** implementada
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-28
- **ADRs relacionados:** [0004](../../adr/0004-config-file-yaml.md), [0005](../../adr/0005-arr-instances-in-config-file.md), [0008](../../adr/0008-sqlite-driver-and-migrations.md), [0009](../../adr/0009-credentials-and-sessions.md)

## Contexto e problema
O legarr não tem login. Quem alcança a porta vê os caminhos da biblioteca, cancela e apaga jobs e enfileira traduções, que podem custar dinheiro no provedor. As specs [0001](../0001-file-translation-core/spec.md) e [0004](../0004-job-persistence-activity/spec.md) aceitaram isso assumindo uma rede local confiável e deixaram a autenticação para uma spec própria. Com a UI pronta, e antes de telas que editem configuração e segredos, essa premissa precisa acabar.

O modelo é o das *arr: um usuário único com senha, criado no primeiro acesso, e uma API key para scripts.

## Objetivos
- Nenhum dado ou ação de `/api/translations` acessível sem credencial.
- Primeiro acesso sem editar arquivos.
- Scripts continuam possíveis, com uma API key.
- Quem administra o servidor recupera o acesso sem perder a fila nem o histórico.

## Fora de escopo
- Vários usuários, papéis e permissões; várias API keys.
- Dispensar o login (rede local, proxy com autenticação, desligar por opção).
- OIDC, OAuth, LDAP, passkeys e segundo fator.
- HTTPS no próprio legarr: continua a cargo do proxy reverso.
- Lista de sessões abertas com encerramento individual.
- Proxies confiáveis para descobrir o IP real do cliente.
- Mudança na autenticação do webhook, que mantém o token por instância (ADR 0005).
- Credenciais no `config.yaml` ou em variáveis de ambiente.
- Recuperação de senha por e-mail.

## Requisitos

### Acesso
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | Todas as rotas de `/api/translations` exigem uma sessão válida ou a API key. Sem credencial válida, respondem `401`, sem dizer se o job existe nem o que falta configurar. Isso vale também antes de a conta existir e com o legarr sem configuração. | obrigatório |
| R2 | Continuam sem login: `GET /api/health`, os arquivos da UI (que não contêm dados), o webhook (com o token próprio) e as rotas de estado, primeiro acesso e login. Uma rota nova em `/api/` é protegida por padrão. | obrigatório |
| R3 | As proteções da 0004 (origem, `Host` e iframe) continuam valendo, também nas rotas novas de autenticação. | obrigatório |

### Primeiro acesso
| ID | Requisito | Prioridade |
|---|---|---|
| R4 | Sem conta, a UI mostra a tela de criação de usuário e senha (com confirmação). Criada a conta, a pessoa já entra logada. Usuário: 1 a 64 caracteres, sem espaços nas pontas. Senha: 8 a 128 caracteres, sem outra regra de composição. | obrigatório |
| R5 | A criação só é aceita da rede local: IP de origem privado, de loopback ou link-local. Se houver cabeçalho de encaminhamento (`X-Forwarded-For`, `X-Real-IP` ou `Forwarded`) com um IP público ou ilegível, é recusada. A recusa é `403`, e a UI explica o que fazer. | obrigatório |
| R6 | Só uma conta pode ser criada. Com a conta criada, a rota responde `409`. Com pedidos simultâneos, só um vence. | obrigatório |
| R7 | Enquanto não há conta, cada subida registra no log um aviso com a instrução de criá-la. Webhooks e a fila funcionam normalmente. | obrigatório |

### Login e sessão
| ID | Requisito | Prioridade |
|---|---|---|
| R8 | O login confere usuário e senha e abre uma sessão. Usuário inexistente e senha errada têm a mesma resposta (`401`) e custo equivalente. | obrigatório |
| R9 | A sessão expira após 30 dias sem uso e se renova com o uso, inclusive o polling de uma aba visível. Sobrevive a reinícios. | obrigatório |
| R10 | O cookie de sessão é `HttpOnly` e `SameSite`, e é `Secure` quando o acesso é por HTTPS, direto ou por proxy (`X-Forwarded-Proto`). O login também funciona em HTTP puro. | obrigatório |
| R11 | Sair encerra a sessão no servidor: o cookie antigo deixa de valer. Sair de todos os dispositivos encerra todas as sessões, inclusive a atual. | obrigatório |
| R12 | Após 5 senhas erradas do mesmo IP em 1 minuto, novas tentativas desse IP recebem `429` com `Retry-After`, mesmo com a senha certa, até a janela passar. Vale também para a senha atual pedida no R14. O IP é o da conexão; cabeçalhos de encaminhamento são ignorados. | obrigatório |
| R13 | Cada falha de login vai para o log com o IP da conexão, em formato estável e documentado, que serve ao fail2ban. O usuário e a senha digitados nunca vão para o log. | obrigatório |

### Conta e API key
| ID | Requisito | Prioridade |
|---|---|---|
| R14 | Dá para trocar o usuário, a senha ou ambos, informando a senha atual. A troca encerra as outras sessões e mantém a atual. | obrigatório |
| R15 | Uma API key global, aleatória e com pelo menos 128 bits, é criada junto com a conta. É aceita só no cabeçalho `X-Api-Key`, nunca na URL. | obrigatório |
| R16 | Dá para ver, copiar e renovar a API key pela UI. Ao renovar, a antiga deixa de valer na hora. | obrigatório |
| R17 | A API key só dá acesso a `/api/translations`. As rotas de conta, sessões e da própria chave exigem uma sessão. | obrigatório |

### UI
| ID | Requisito | Prioridade |
|---|---|---|
| R18 | Sem sessão, qualquer endereço da UI mostra o login e, depois dele, volta ao endereço pedido. Uma sessão que expira ou é encerrada com a UI aberta leva ao login na próxima chamada, e o polling para. | obrigatório |
| R19 | A seção Configurações → Segurança (`/settings/security`) reúne a troca de usuário e senha, a API key e Sair de todos os dispositivos. A API key aparece oculta até a pessoa pedir para ver. Renovar a chave e sair de todos pedem confirmação. Sair fica visível em todas as telas. | obrigatório |
| R20 | Os formulários funcionam por teclado e com gerenciadores de senha (`autocomplete`), e os erros são em pt-BR e anunciados a leitores de tela. | obrigatório |

### Recuperação e dados
| ID | Requisito | Prioridade |
|---|---|---|
| R21 | `legarr reset-auth` apaga a conta e todas as sessões e reabre o primeiro acesso, preservando a fila, o histórico e a API key. Pode ser chamado com o legarr parado ou rodando (`docker exec`); nesse caso, vale a partir da próxima subida, e o comando avisa que é preciso reiniciar. | obrigatório |
| R22 | A senha é guardada só como hash lento com sal, e o token de sessão só como hash. A API key fica legível no banco, porque a UI a mostra; o arquivo tem permissão `0600`. Senha, tokens e API key nunca aparecem em logs ou erros. | obrigatório |
| R23 | Um banco da 0004 é migrado na subida sem perder jobs. | obrigatório |

## Critérios de aceite

**Acesso**
- **CA1 (R1)** — Dada uma conta criada, quando cada rota de `/api/translations` é chamada sem credencial, com cookie inválido ou com API key errada, então responde `401` e nenhum job é criado, alterado ou apagado.
- **CA2 (R1)** — Dado um legarr sem conta ou sem configuração, quando `/api/translations` é chamada sem credencial, então responde `401`, sem a lista `missing`.
- **CA3 (R1, R15)** — Dada a API key certa em `X-Api-Key`, quando `/api/translations` é chamada, então responde como antes desta spec. A mesma chave na query string responde `401`.
- **CA4 (R2)** — Dado nenhum login, quando se chamam `GET /api/health`, `/`, `/activity/history` e um webhook com token válido, então respondem como hoje. `legarr healthcheck` continua passando.
- **CA5 (R3)** — Dada uma chamada às rotas de autenticação vinda de outra origem ou com `Host` público desconhecido, então responde `403`.

**Primeiro acesso**
- **CA6 (R4)** — Dado um legarr sem conta, quando se envia usuário e senha válidos, então a conta existe, a resposta traz o cookie de sessão e `/api/translations` responde com ele.
- **CA7 (R4)** — Dados usuário vazio, com 65 caracteres ou com espaço nas pontas, ou senha com 7 ou 129 caracteres, então responde `400` e nenhuma conta é criada.
- **CA8 (R5)** — Dada uma conexão de IP público, ou de IP privado com IP público ou ilegível em um cabeçalho de encaminhamento, quando tenta criar a conta, então responde `403`. De `127.0.0.1`, `192.168.0.10`, `172.17.0.1`, `::1` e `fd00::1`, então é aceita.
- **CA9 (R6)** — Dados dez pedidos de criação simultâneos, então um é aceito, nove recebem `409` e só a conta do vencedor existe.
- **CA10 (R7)** — Dado um legarr configurado e sem conta, quando sobe, então o log traz o aviso, e um webhook válido é traduzido até o fim. Com conta, não há aviso.

**Login e sessão**
- **CA11 (R8)** — Dados um usuário inexistente e uma senha errada, então as duas respostas são idênticas, e a verificação do hash é feita nos dois casos.
- **CA12 (R9)** — Dada uma sessão usada no 29º dia, então ela vale no 58º. Dada uma sessão sem uso por mais de 30 dias, então responde `401`. Uma sessão válida continua valendo após reiniciar o servidor.
- **CA13 (R10)** — Dado um login em HTTP puro, então o cookie tem `HttpOnly` e `SameSite` e não tem `Secure`. Com `X-Forwarded-Proto: https`, então tem também `Secure`.
- **CA14 (R11)** — Dadas duas sessões, quando uma sai, então o cookie dela responde `401` e o da outra continua valendo. Quando uma sai de todos os dispositivos, então as duas respondem `401`.
- **CA15 (R12)** — Dadas 5 senhas erradas de um IP em 1 minuto, quando ele tenta de novo com a senha certa, então recebe `429` com `Retry-After`, e outro IP entra normalmente. Passada a janela, o primeiro entra. Mudar `X-Forwarded-For` não escapa do limite.
- **CA16 (R13)** — Dada uma falha de login, então o log tem uma linha com o IP da conexão e não contém o usuário nem a senha digitados.

**Conta e API key**
- **CA17 (R14)** — Dadas duas sessões, quando uma troca a senha com a senha atual certa, então a outra responde `401`, a atual continua, a senha antiga não entra e a nova entra. Com a senha atual errada, então nada muda.
- **CA18 (R16)** — Dada a renovação da API key, então a antiga responde `401`, a nova funciona e as sessões continuam valendo.
- **CA19 (R17)** — Dada só a API key, quando se tenta ver ou renovar a chave, trocar a senha ou encerrar sessões, então responde `401` e nada muda.

**UI**
- **CA20 (R4, R5)** — Dado um legarr sem conta, quando a UI abre, então mostra a criação de conta. Senhas diferentes na confirmação não são enviadas. O `403` do R5 aparece com a orientação de acessar pela rede local.
- **CA21 (R18)** — Dado alguém sem sessão em `/activity/history`, quando entra, então vê o Histórico. Dada uma sessão que expira com a Fila aberta, então a UI mostra o login e o polling para.
- **CA22 (R12, R20)** — Dada uma senha errada, então o erro aparece em pt-BR em um elemento anunciado, e o usuário digitado é mantido. Dado um `429`, então a mensagem diz quanto esperar.
- **CA23 (R19)** — Dada a tela Segurança, então a API key começa oculta e pode ser vista e copiada. Renovar e sair de todos só agem após a confirmação. Sair, em qualquer tela, leva ao login.

**Recuperação e dados**
- **CA24 (R21)** — Dado um legarr parado com conta, sessões, jobs e API key, quando roda `legarr reset-auth` e sobe, então o primeiro acesso está aberto, os cookies antigos respondem `401`, e os jobs e a API key são os mesmos.
- **CA25 (R21)** — Dado um legarr rodando, quando se executa `legarr reset-auth`, então o comando avisa para reiniciar e o servidor segue funcionando. Após o reinício, vale o CA24, e um segundo reinício não apaga a conta nova. Na imagem Docker, isso funciona com `docker exec` e com `PUID` diferente de 0.
- **CA26 (R22)** — Dados criação de conta, login, troca de senha e renovação da chave, então a senha e o token de sessão não aparecem no arquivo do banco, e nenhum segredo aparece no log.
- **CA27 (R23)** — Dado um banco criado pela 0004 com jobs na fila e no histórico, quando o servidor sobe, então os jobs são os mesmos e o primeiro acesso está aberto.

## Casos de borda e erros
- **Banco falha ao gravar** conta, sessão ou chave: `500`, sem conta parcial nem cookie. Uma falha ao verificar a sessão também nega o acesso (`500`), nunca libera.
- **Corpo inválido ou grande demais** nas rotas novas: `400` ou `413`.
- **Duas credenciais no mesmo pedido** (cookie e API key): basta uma ser válida.
- **`reset-auth` sem conta criada** ou repetido: termina com sucesso, sem efeito adicional.
- **`reset-auth` sem permissão no diretório de configuração:** código de saída ≠ 0 e erro que cita o caminho.
- **Relógio atrasado ou adiantado:** só afeta a validade das sessões; no pior caso, pede login de novo.
- **Memória do limite por IP:** é limitada, mesmo com tentativas de muitos IPs. O limite zera ao reiniciar.
- **Atrás de um proxy**, todos os clientes dividem o mesmo limite de tentativas, porque o IP da conexão é o do proxy.

## Invariantes (o que não pode mudar)
- Autenticação, respostas e formato do webhook.
- `GET /api/health` e `legarr healthcheck` sem credencial.
- Com credencial válida, os contratos de `/api/translations`.
- O `config.yaml` não ganha chaves, e o legarr não o reescreve (ADR 0004).
- Vídeos e legendas não são tocados por nenhuma ação desta spec.
- `LEGARR_ALLOWED_HOSTS` e as proteções de origem e iframe.

## Restrições
- **Mudança incompatível para scripts:** quem usa `/api/translations` por `curl` passa a precisar da API key. Vai no `CHANGELOG.md` com a instrução de atualização.
- **Risco aceito no primeiro acesso:** alguém que já esteja na rede local pode criar a conta antes do dono. Um proxy ou túnel que não envie cabeçalho de encaminhamento faz um acesso externo parecer local. A documentação recomenda criar a conta antes de expor o legarr.
- **HTTP puro:** senha, cookie e API key passam em texto claro na rede. A documentação recomenda HTTPS no proxy para acesso externo.
- Verificar uma senha deve ser lento de propósito, mas sem travar as outras requisições. Verificar sessão ou API key não pode deixar o polling perceptivelmente mais lento.
- Preferir a stdlib; uma dependência nova para o hash precisa de justificativa no ADR.

## Questões em aberto
- [x] Algoritmo e parâmetros do hash de senha: PBKDF2-HMAC-SHA256 da stdlib, 600 mil iterações ([ADR 0009](../../adr/0009-credentials-and-sessions.md)).
- [x] `reset-auth` com o servidor rodando: arquivo de pedido em `/config`, consumido na subida (ADR 0009).
- [x] Nomes e formatos das rotas novas: [plan.md](plan.md), em Contratos alterados.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-28 | Criação e aprovação | Entrevista `/spec` |
| 2026-12-29 | R12 e R13 passam a usar o IP do cliente, e o limite conta por `/64` em IPv6 | Substituídos em parte pela [spec 0006](../0006-trusted-proxies/spec.md) |
| 2026-12-28 | Questões em aberto resolvidas | `/plan` e ADR 0009 |
| 2026-12-28 | Status → implementada | PRs #13 (conta, sessões e API key) e #14 (UI e exigência do login) mergeados, com CI verde na `main` |
