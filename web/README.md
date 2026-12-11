# Linka — web

SvelteKit (Svelte 5) jeviště pro demo Linka: pohledy Hovor, Zeptej se, Zhodnocení, Co se stalo potom
a Velký obraz, plus `/director` a `/join`. Režimy ŽIVĚ (SSE z backendu) a ZÁZNAM (kazeta a balíček).

```
npm install
npm run dev                      # http://localhost:5173/?mode=replay&cassette=/dev/cassette-dev.jsonl
npm run check && npm run build && npm test && npm run e2e
```

Podrobnosti: [`../docs/web.md`](../docs/web.md).
