# Web (SvelteKit)

Jeviště, `/director` a `/join` pro Linku. Plán §8, kontrakty `contracts/events.md` a `contracts/api.md`.

## Spuštění

```
cd web
npm install
npm run dev            # vývoj, /api a /audio proxy na localhost:8700 (přepíše LINKA_API)
npm run dev-data       # znovu vyrobí vývojová data ve static/dev (potřebuje ffmpeg)
npm run check && npm run build && npm test && npm run e2e   # gate
npm run screens        # snímky všech pohledů 1920×1080 a 1280×720 do web/screenshots/
```

Build je v `web/build` (adapter-static, SPA fallback `index.html`). Backend ho kopíruje do
`internal/webui/dist` a servíruje na `/`; API cesty jsou relativní (`/api/…`, `/audio/…`, `/healthz`).

## Režimy

UI je čistá funkce proudu událostí. Režim se volí adresou:

| Adresa | Režim |
|---|---|
| `/` | ŽIVĚ: `GET /api/state` + SSE `/api/events`. Když server neběží a vedle aplikace leží `cassette.jsonl`, přepne na balíček. |
| `/?mode=replay&bundle=/cesta/` | ZÁZNAM z balíčku (`cassette.jsonl`, `state.json`, `calls/`, `qa_cache.json`, `audio/`) |
| `/?mode=replay&cassette=/dev/cassette-dev.jsonl` | ZÁZNAM, balíček = adresář kazety (vývojová data) |

Další parametry: `speed=20` (násobek času), `autoplay=1` (kroky jdou samy, schválení runbooku také),
`beat=B5` (skok na krok), `at=<ms do kroku>|end`, `view=1..5` (vynucený pohled).

Ovládání jeviště: mezerník = další krok (záznam; živě s uloženým klíčem režiséra), šipka vlevo = předchozí,
`R` = přepnout na záznam, `P` = pauza, `1`–`5` = pohled. Kliknutí na krok v horní lince mění jen pohled.
V záznamu se přehrávání před `runbook.approved` zastaví, dokud někdo neklikne na Schválit (bez `autoplay`).

## Architektura

- `src/lib/types.ts` typy podle kontraktů, `events.ts` validace obálek a kazety.
- `src/lib/state/reducer.ts` čistý reducer `(stav, obálka) → stav`, neznámé typy ignoruje; `selectors.ts` odvozené hodnoty.
- `src/lib/source/` `LiveSource` (SSE přes fetch, obnova s `Last-Event-ID` a `?since=`, reset při novém `run`) a
  `ReplaySource` (časování podle `wall_ms` v kroku; v `realtime` kroku podle `audio.currentTime`, takže pauza a posun zvuku fungují;
  skok na krok = přehrání reducerem bez prodlev).
- `src/lib/api/` `HttpApi` a `BundleApi` (stejné tvary, v záznamu `qa_cache.json` s časováním tokenů), `DirectorApi`.
- `src/lib/app.svelte.ts` store stránky, `views/` pět pohledů, `ui/` komponenty.
- Fonty IBM Plex z `@fontsource`, grafy ECharts (tree-shaken, SVG). Nic z CDN.

## Otevřené body ke kontraktům

- „Přepnout na záznam" z živého režimu: kontrakt neříká, kde klient najde kazetu. Web čeká balíček na `/replay/`
  (`/replay/cassette.jsonl`, `/replay/state.json`, …).
- `measured.bench` nemá pevná pole; web čte hovory za hodinu z `calls_per_hour` (případně `calls_per_h`).
  Bez měření ukazuje Kč/hovor jako „—".
- `/join`: kontrakt nemá kanál pro odpověď na otázku z publika. Telefon proto po `POST /api/join/ask` sám volá
  `POST /api/calls/{id}/ask` a odpověď streamuje.
- `story.beat` po resetu: pohled se řídí `beat` z události; vzorky v `samples.jsonl` nemají `story.beat` pro B5 a B6.
