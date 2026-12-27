---
paths:
  - "web/**"
---
- Comandos do frontend sempre via `just` (que usa `pnpm -C web`); nunca `npm`/`yarn`.
- Visual alinhado ao Sonarr/Radarr: layout com sidebar à esquerda, tema escuro por padrão, tabelas densas. Reaproveite componentes antes de criar novos.
- Chamadas à API só em `/api/...` relativo (o Vite faz proxy no dev; em produção é a mesma origem).
- Testes com Testing Library: consulte por papel/texto acessível (`getByRole`), não por classe CSS.
