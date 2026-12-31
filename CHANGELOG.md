# Changelog

Todas as mudanças relevantes para usuários deste projeto. Formato baseado em [Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/); versionamento [SemVer](https://semver.org/lang/pt-BR/).

## [Unreleased]

<!-- Seções possíveis: Added, Changed, Deprecated, Removed, Fixed, Security -->

## [0.2.0] - 2026-12-30

### Added
- Login: no primeiro acesso, a UI pede para criar um usuário e uma senha, o que só é aceito a partir da rede local. A sessão dura 30 dias sem uso e sobrevive a reinícios.
- Configurações → **Segurança**: troca de usuário e senha, API key (ver, copiar e renovar) e **Sair de todos os dispositivos**.
- `legarr reset-auth` recupera o acesso: apaga a conta e as sessões na próxima subida, sem perder a fila, o histórico nem a API key.
- Cada falha de login gera uma linha estável no log, com o IP, que serve ao fail2ban.
- `LEGARR_TRUSTED_PROXIES` declara o seu proxy reverso (IPs ou blocos CIDR). Com ela, o limite de senhas erradas e o log usam o IP de cada cliente, e não o do proxy. Se o legarr receber um `X-Forwarded-For` de outro endereço, avisa uma vez no log.
- Primeira tela da UI web, **Atividade**, no visual das *arr: a Fila, com o progresso do job em andamento, e o Histórico, com o motivo de cada falha ou job pulado. Dá para traduzir um vídeo pelo caminho, cancelar, tentar novamente, remover e limpar o histórico.
- A fila e o histórico sobrevivem a reinícios, atualizações e quedas. Os jobs ficam em `$LEGARR_CONFIG_DIR/legarr.db` (SQLite), criado na primeira subida; o `/config` precisa estar em disco local. Um job interrompido por três quedas termina como `failed` (`interrupted`).
- `GET /api/translations?state=active|finished` lista a fila e o histórico, com paginação.
- `POST /api/translations/{id}/cancel` cancela um job (novo status `canceled`), e `POST /api/translations/{id}/retry` repete um que falhou, foi pulado ou foi cancelado.
- `DELETE /api/translations/{id}` remove um job terminado, e `DELETE /api/translations` limpa o histórico. Vídeos e legendas não são tocados.

### Changed
- **Incompatível:** `/api/translations` exige login ou a API key no cabeçalho `X-Api-Key`; sem isso, responde `401`. **Ao atualizar:** faça um backup do `/config`, abra a UI pela rede local, crie a conta e inclua nos scripts a chave de Configurações → Segurança. O webhook do Sonarr e do Radarr não muda.
- O banco ganha tabelas novas na primeira subida. Faça um backup do `/config` antes de atualizar: para voltar a uma versão anterior, é preciso restaurá-lo.
- O caminho do vídeo é validado de novo quando chega a vez do job. Se não valer mais, o job termina como `failed` (`invalid_path`).

### Fixed
- Uma legenda embutida grande demais termina com o motivo certo (limite de tamanho), e não com um erro genérico do `ffmpeg`.

### Security
- Senha guardada com PBKDF2, sessões guardadas só como hash e limite de 5 senhas erradas por minuto por IP (por bloco `/64` em IPv6).
- As chamadas que alteram dados em `/api/translations` respondem `403` a navegadores vindos de outra origem.
- `/api/translations` responde `403` quando é acessado por um nome público desconhecido (proteção contra DNS rebinding). **Se você acessa o legarr por um domínio próprio, defina `LEGARR_ALLOWED_HOSTS`.** IPs e nomes locais continuam funcionando.
- O legarr não pode mais ser exibido em um iframe, contra clickjacking.

## [0.1.0] - 2026-12-27

### Added
- Esqueleto do serviço: servidor HTTP com `GET /api/health` e a base da UI web (React), já embutida no binário, ainda sem telas.
- Tradução de legendas por arquivo: `POST /api/translations` com o caminho de um vídeo detecta se já há legenda pt-BR, escolhe a melhor legenda de origem (externa ou embutida, SRT ou ASS), traduz em lotes com um LLM compatível com OpenAI (Ollama, OpenRouter…) preservando tempos e estilos, e grava `<vídeo>.pt-BR.srt|ass` ao lado do vídeo. O andamento fica em `GET /api/translations/{id}`.
- Configuração em `$LEGARR_CONFIG_DIR/config.yaml`, criado com valores padrão na primeira subida, com sobreposição por variáveis `LEGARR_*`.
- Tradução automática pelo webhook do Sonarr e do Radarr: `POST /api/webhooks/{instância}`, autenticado por Basic auth com um token por instância, enfileira a tradução de cada arquivo importado ou atualizado. O legarr pede à *arr um rescan quando a legenda é gravada. As instâncias, com `path_mappings` para caminhos diferentes, ficam na nova chave `instances` do `config.yaml`. `GET /api/translations/{id}` mostra a origem (`trigger`) e o resultado do rescan (`rescan`) nos jobs de webhook.
- Imagem Docker `ghcr.io/felipecaninnovaes/legarr` (`linux/amd64` e `linux/arm64`) com `ffmpeg`, no modelo das *arr: configuração em `/config`, `PUID`/`PGID` para o dono das legendas, `TZ` e `HEALTHCHECK`. Tags `latest`/`X.Y.Z`/`X.Y` nas releases e `edge` na `main`, com SBOM e atestação de proveniência. Inclui um `docker-compose.example.yml`.
- Subcomando `legarr healthcheck`, que sai com `0` se `GET /api/health` responder `200`.
- O log de subida mostra a versão (`version=`), e o encerramento limpo registra `legarr stopped`.

[Unreleased]: https://github.com/felipecaninnovaes/legarr/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/felipecaninnovaes/legarr/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/felipecaninnovaes/legarr/releases/tag/v0.1.0
