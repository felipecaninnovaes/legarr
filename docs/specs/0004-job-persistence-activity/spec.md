# 0004 — Persistência de jobs e tela de Atividade

- **Status:** implementada
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-28
- **ADRs relacionados:** [0003](../../adr/0003-go-react-single-binary-stack.md); novo ADR no `/plan` para o driver SQLite e as migrações

## Contexto e problema
O legarr já traduz sozinho o que o Sonarr e o Radarr importam ([0001](../0001-file-translation-core/spec.md), [0002](../0002-arr-webhooks/spec.md)), mas a fila vive em memória. Reiniciar ou atualizar o container perde os jobs pendentes, e a *arr não reenvia o webhook. Além disso, quem administra o servidor não tem como ver o que está na fila, o que foi traduzido ou por que algo falhou: a UI não tem telas e a API só consulta um job por vez, pelo ID.

Esta spec guarda os jobs em SQLite, retoma o trabalho na subida e entrega a primeira tela da UI: Atividade, com fila e histórico.

## Objetivos
- Nenhum job aceito se perde quando o legarr reinicia, seja por atualização, seja por queda.
- Ver na UI a fila, o progresso e o histórico, com o motivo de cada falha ou job pulado.
- Agir pela UI: traduzir por caminho, cancelar, tentar novamente e limpar o histórico.

## Fora de escopo
- Autenticação da UI e da API (próxima spec). Vale a premissa de rede local da 0001.
- Retomar uma tradução do último lote concluído: o job interrompido recomeça do início.
- Retenção automática do histórico: ele fica guardado até ser limpo à mão.
- Tempo real por SSE ou WebSocket.
- Navegador de arquivos, listagem ou varredura da biblioteca.
- Edição de configuração pela UI; `config.yaml` continua a única fonte de configuração.
- Reordenar ou pausar a fila; mais de um worker.
- Busca e filtros no histórico, além da paginação.
- i18n: a UI fica só em pt-BR.

## Requisitos

### Persistência e retomada
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | Os jobs devem ficar em um banco SQLite em `$LEGARR_CONFIG_DIR/legarr.db`, criado na primeira subida com permissão `0600`. São guardados todos os campos que a API expõe, inclusive `trigger` e `rescan`, e a ordem da fila. | obrigatório |
| R2 | `POST /api/translations` e o webhook só respondem `202` depois de o job estar gravado. Se a gravação falhar, respondem `500` e nenhum job é criado. | obrigatório |
| R3 | Na subida, os jobs `queued` voltam para a fila na ordem original. | obrigatório |
| R4 | No encerramento limpo, o job em andamento volta a `queued` à frente da fila, sem virar `failed`. Isso não conta como interrupção. | obrigatório |
| R5 | Um job encontrado como `running` na subida foi interrompido por uma queda. Ele volta à frente da fila e recomeça do início. Na 3ª interrupção, termina como `failed` com motivo `interrupted`. | obrigatório |
| R6 | Antes de executar um job, o caminho passa de novo pela validação da 0001 (R12). Se não for mais válido (ex.: `media_roots` mudou), o job termina como `failed` com motivo `invalid_path`, sem ler o arquivo. | obrigatório |
| R7 | Um job `done` cujo rescan ficou `pending` tem o rescan pedido de novo na subida. Se a instância não existir mais no `config.yaml`, o rescan termina como `failed`. | obrigatório |
| R8 | Se o banco não abrir (corrompido, sem permissão, de versão mais nova), o servidor encerra com código ≠ 0 e um erro que cita o arquivo e a causa. O legarr nunca apaga nem recria o banco sozinho. | obrigatório |
| R9 | O esquema é versionado, e as migrações rodam na subida, cada uma de forma atômica. | obrigatório |

### API
| ID | Requisito | Prioridade |
|---|---|---|
| R10 | `GET /api/translations?state=active\|finished&page=1&page_size=50` responde `{page, page_size, total, items}`, com itens no formato de `GET /api/translations/{id}`. `active` traz o job em andamento e depois a fila, em ordem de execução. `finished` traz do término mais recente ao mais antigo. `state` é obrigatório; `page` ≥ 1; `page_size` de 1 a 200. Valor inválido responde `400`. | obrigatório |
| R11 | `POST /api/translations/{id}/cancel` cancela um job ativo. Na fila, ele vira `canceled` na hora (`200`). Em andamento, a execução é interrompida (`202`) e o job termina como `canceled`, sem gravar legenda. Se a legenda já tiver sido gravada quando o pedido chegar, vale `done`. Job já terminado responde `409`. | obrigatório |
| R12 | `POST /api/translations/{id}/retry` cria um job novo para o mesmo vídeo a partir de um job `failed`, `skipped` ou `canceled`, com a mesma validação e deduplicação do `POST /api/translations`. O novo job herda o `trigger`, para que o rescan aconteça. O original fica no histórico. Outros estados respondem `409`. | obrigatório |
| R13 | `DELETE /api/translations/{id}` apaga um job terminado (`204`); job ativo responde `409`. `DELETE /api/translations` apaga todos os terminados e responde `200` com `{"deleted": n}`. Nenhum dos dois toca em arquivos de mídia ou legenda. | obrigatório |
| R14 | ID inexistente em R11, R12 e R13 responde `404`. Sem configuração completa, todas as rotas novas respondem `503` como as atuais. | obrigatório |
| R15 | As rotas que alteram dados em `/api/translations` rejeitam com `403` requisições de navegador vindas de outra origem. Clientes que não são navegadores (`curl`, scripts) continuam funcionando. Todas as rotas de `/api/translations`, inclusive as de leitura, rejeitam com `403` um `Host` que seja nome público e não esteja em `LEGARR_ALLOWED_HOSTS`; IPs, `localhost`, nomes sem ponto e sufixos de rede local são sempre aceitos. Nenhuma resposta pode ser exibida em um iframe. | obrigatório |

### UI
| ID | Requisito | Prioridade |
|---|---|---|
| R16 | A UI tem a estrutura visual das *arr (barra lateral e barra de ações) com a seção Atividade: Fila (`/activity/queue`) e Histórico (`/activity/history`). `/` leva à Fila. Os endereços funcionam ao recarregar a página. Os textos ficam em pt-BR. | obrigatório |
| R17 | A Fila mostra vídeo, estado, origem (manual ou nome da instância), data de criação e, no job em andamento, o progresso em falas. Cada job tem a ação Cancelar. | obrigatório |
| R18 | O Histórico mostra vídeo, resultado, motivo em texto legível, idioma de origem, situação do rescan e data de término, com paginação. As ações são Tentar novamente (`failed`, `skipped`, `canceled`), Remover e Limpar histórico, esta com confirmação. | obrigatório |
| R19 | Um formulário Traduzir vídeo recebe um caminho absoluto e o envia ao `POST /api/translations`. O erro da API aparece no formulário, sem perder o que foi digitado. | obrigatório |
| R20 | Os dados se atualizam por polling a cada 5 s, só com a aba visível, e logo após cada ação. | obrigatório |
| R21 | A UI trata lista vazia, carregamento, falha de conexão (mantém os últimos dados e avisa) e legarr sem configuração (lista o que falta no `config.yaml`). | obrigatório |
| R22 | Tabelas, botões, progresso e diálogos são utilizáveis por teclado e têm nomes acessíveis. | desejável |

## Critérios de aceite

**Persistência e retomada**
- **CA1 (R1)** — Dado um diretório de configuração vazio, quando o servidor sobe, então `legarr.db` existe com permissão `0600`.
- **CA2 (R1)** — Dado um job de webhook `done` com origem, progresso, `trigger` e `rescan`, quando o servidor reinicia, então `GET /api/translations/{id}` responde o mesmo corpo de antes.
- **CA3 (R2)** — Dado um banco que falha ao gravar, quando chega um `POST /api/translations` ou um webhook, então a resposta é `500` e nenhum job é executado.
- **CA4 (R3)** — Dados três jobs na fila, quando o servidor reinicia, então eles rodam na ordem original.
- **CA5 (R4)** — Dado um job em andamento e outro na fila, quando o servidor recebe `SIGTERM` e sobe de novo, então o primeiro recomeça antes do outro, nenhum aparece como `failed` e não há temporário no diretório do vídeo.
- **CA6 (R5)** — Dado um job gravado como `running` com 0 ou 1 interrupção, quando o servidor sobe, então ele volta à frente da fila. Com 2 interrupções anteriores, então termina `failed` com `interrupted` e o tradutor não é chamado.
- **CA7 (R6)** — Dado um job na fila cujo vídeo saiu de `media_roots` ou foi apagado, quando chega a vez dele, então termina `failed` com `invalid_path`, e o job seguinte roda.
- **CA8 (R7)** — Dado um job `done` com rescan `pending`, quando o servidor sobe, então o rescan é pedido uma vez e o resultado é gravado. Dada uma instância removida, então o rescan fica `failed`.
- **CA9 (R8)** — Dado um `legarr.db` com conteúdo inválido, ou com versão de esquema maior que a conhecida, quando o servidor sobe, então encerra com código ≠ 0, o erro cita o caminho e o arquivo fica intacto byte a byte.
- **CA10 (R9)** — Dada uma migração que falha no meio, quando o servidor sobe, então o esquema e os dados anteriores continuam como estavam.

**API**
- **CA11 (R10)** — Dados um job em andamento, dois na fila e três terminados, quando se consulta cada `state`, então `active` traz 3 itens em ordem de execução e `finished` traz 3 do mais recente ao mais antigo, com `total` correto.
- **CA12 (R10)** — Dados 5 terminados e `page_size=2`, então a página 3 traz 1 item e a página 4 traz `items: []`, ambas com `total: 5`.
- **CA13 (R10)** — Dado `state` ausente ou desconhecido, `page=0`, `page_size=201` ou valor não numérico, então a resposta é `400`.
- **CA14 (R11)** — Dado um job na fila, quando é cancelado, então vira `canceled` e o tradutor nunca é chamado para ele.
- **CA15 (R11)** — Dado um job em andamento, quando é cancelado, então termina `canceled`, nenhum `.pt-BR.*` nem temporário fica no diretório, e o próximo job roda.
- **CA16 (R11)** — Dado um job terminado, quando se pede o cancelamento, então a resposta é `409` e ele não muda.
- **CA17 (R12)** — Dado um job de webhook `failed`, quando é repetido, então nasce um job com outro ID e o mesmo `trigger`, o original continua no histórico, e o rescan é pedido se o novo terminar `done`.
- **CA18 (R12)** — Dado que o vídeo já tem um job ativo, quando se repete um job antigo dele, então a resposta é `200` com o job ativo. Dado um job `done` ou ativo, então `409`. Dado um vídeo que não existe mais, então `400`.
- **CA19 (R13)** — Dados um job ativo e dois terminados, quando se chama `DELETE /api/translations`, então a resposta é `{"deleted": 2}`, o ativo continua e as legendas geradas seguem no disco.
- **CA20 (R13)** — Dado um job terminado, quando é apagado pelo ID, então a resposta é `204` e o `GET` seguinte é `404`. Dado um job ativo, então `409`.
- **CA21 (R14)** — Dado um ID inexistente, então cancelar, repetir e apagar respondem `404`. Dado um legarr sem configuração, então as rotas novas respondem `503` com `missing`.
- **CA22 (R15)** — Dada uma requisição com `Sec-Fetch-Site: cross-site` a cada rota que altera dados, então a resposta é `403` sem efeito. Sem cabeçalhos de navegador, ela é processada.
- **CA31 (R15)** — Dado um `Host` de nome público desconhecido, então toda rota de `/api/translations` responde `403` sem efeito. Dado um IP, um nome local ou um nome de `LEGARR_ALLOWED_HOSTS`, ela é processada.
- **CA32 (R15)** — Dada qualquer resposta do legarr, então ela traz `Content-Security-Policy: frame-ancestors 'none'` e `X-Frame-Options: DENY`.

**UI**
- **CA23 (R16)** — Dado o endereço `/`, então a Fila aparece. Dado `/activity/history` aberto direto, então o Histórico aparece.
- **CA24 (R17)** — Dado um job em andamento com 50 de 120 falas, então a Fila mostra o progresso `50/120`. Quando se clica em Cancelar, então a API é chamada e a lista se atualiza.
- **CA25 (R18)** — Dados jobs com cada código de motivo conhecido, então o Histórico mostra um texto em pt-BR para cada um. Dado um código desconhecido, então mostra o próprio código.
- **CA26 (R18)** — Dados jobs `done` e `failed`, então só o `failed` oferece Tentar novamente. Dado Limpar histórico, então a API só é chamada depois da confirmação.
- **CA27 (R18)** — Dado um histórico de 60 jobs, quando se avança a página, então a segunda página é pedida e exibida.
- **CA28 (R19)** — Dado um caminho recusado com `400`, então a mensagem aparece no formulário e o texto digitado continua lá. Dado um caminho aceito, então o job aparece na Fila.
- **CA29 (R20)** — Dada a aba visível, então há nova consulta a cada 5 s. Dada a aba oculta, então não há consultas; ao voltar, há uma imediata.
- **CA30 (R21)** — Dados uma lista vazia, uma falha de rede depois de dados carregados e um `503` com `missing`, então a UI mostra, respectivamente, o aviso de lista vazia, os últimos dados com aviso de conexão e as configurações que faltam.

## Casos de borda e erros
- **Queda entre gravar a legenda e gravar o resultado no banco:** o job roda de novo e termina `skipped` (`already_has_portuguese`), sem rescan. A legenda está correta; a *arr a reconhece no próximo rescan periódico. Aceito.
- **Falha de escrita no banco com um job em andamento:** o erro vai para o log e o worker continua. Na próxima subida, vale o último estado gravado.
- **Cancelar duas vezes o mesmo job em andamento:** a segunda chamada tem o mesmo efeito da primeira, ou `409` se ele já terminou.
- **Novo pedido para um vídeo cujo job está sendo cancelado:** devolve o job existente até ele terminar.
- **Cancelar durante o rescan:** o job já está `done`; responde `409`.
- **Histórico alterado entre páginas:** itens podem se repetir ou pular de página; o polling corrige. Página que ficou além do fim volta para a última.
- **Lista longa na fila:** a Fila também é paginada.

## Invariantes (o que não pode mudar)
- Os campos e códigos atuais de `POST /api/translations`, `GET /api/translations/{id}` e do webhook continuam iguais; `canceled` e os motivos novos são aditivos.
- O legarr nunca modifica nem apaga vídeos ou legendas existentes, e nenhuma legenda parcial é gravada.
- Um job por vez, e no máximo um job ativo por vídeo.
- O núcleo depende só de portas: SQLite fica em um adapter da porta `Store`.
- Segredos não aparecem no banco, em logs nem em respostas.
- Binário único com `CGO_ENABLED=0`, para `linux/amd64` e `linux/arm64`.
- O `config.yaml` não ganha chaves e não é reescrito.

## Restrições
- **Segurança:** consultas parametrizadas. Sem autenticação, qualquer pessoa na rede local pode ver os caminhos, cancelar jobs e limpar o histórico; o README deve dizer isso e recomendar não expor a porta à internet.
- **Desempenho:** com 50 mil jobs no histórico, uma página da listagem responde em menos de 200 ms em uma máquina de desenvolvimento.
- **Operação:** um só processo por banco. O README deve explicar que `/config` precisa ficar em disco local (SQLite não é confiável em NFS/SMB) e como fazer backup.
- **Dependências:** o driver SQLite é novo e precisa ser Go puro. Para a UI, dependências novas (ex.: roteador) precisam de justificativa no `/plan`.
- **Entrega:** dois PRs. O primeiro traz persistência e API (R1 a R15); o segundo, a UI (R16 a R22).

## Questões em aberto
- [ ] Driver SQLite em Go puro e mecanismo de migração → ADR no `/plan`.
- [ ] Roteador e abordagem de estilo da UI → `/plan`.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-28 | Criação e aprovação | — |
| 2026-12-28 | R15 passa a validar o `Host` (`LEGARR_ALLOWED_HOSTS`); novo CA31 | A revisão de segurança mostrou que DNS rebinding contorna a checagem de origem |
| 2026-12-28 | R15 passa a proibir a exibição em iframe; novo CA32 | A revisão de segurança mostrou que um site podia embutir a UI e induzir cliques (clickjacking) |
| 2026-12-28 | Status → implementada | PRs #10 (jobs e API) e #11 (tela de Atividade) mergeados, com CI verde na `main` |
