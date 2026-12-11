# Backend (Go)

Plán §3, §5, §7, §10; kontrakty `contracts/`. Jedna binárka `linka` s podpříkazy.

## Rychlý start

```
# 1. Postgres (na sandboxu, jen služba postgres; port 127.0.0.1:15432, tunel z Macu)
docker compose -f deploy/compose.yaml up -d postgres

# 2. konfigurace: deploy/linka.yaml + vedle něj gitignorovaný deploy/linka.local.yaml
#    (porty tunelu, cesta k datové sadě); tajné hodnoty v .env (viz .env.example)

# 3. web do binárky (bez web/build/dev) a sestavení
(cd web && npm run build) && go run ./cmd/webdist && go build -o bin/linka ./cmd/linka

# 4. data, kalibrace, provoz
bin/linka seed                      # idempotentní, run 0
bin/linka eval hints                # report/hints_eval.json + návrh tau_show
bin/linka eval clusters             # report/clusters_eval.json + návrh tau_cluster
bin/linka serve -record recordings/demo-<datum>.jsonl
bin/linka bench                     # report/bench.json
```

Vývoj bez GPU okna: `bin/linka fakemodels` (deterministické falešné LLM, embeddingy, Whisper,
DCGM na `127.0.0.1:18900`) a konfigurace s `base_url: http://127.0.0.1:18900/v1`. Výstupy
falešných modelů jsou jen heuristika pro vývoj UI, nikdy obsah dema. Použij samostatnou databázi.

## Podpříkazy

| Příkaz | Co dělá |
|---|---|
| `serve [-record x.jsonl] [-listen :8700]` | API + SSE + vložený web; při startu nový run (B0). `-record` píše kazetu (při resetu rotuje na `x.runN.jsonl`) |
| `seed [-limit N] [-workers 16] [-json-object] [-force-kb] [-force-templates] [-skip-day]` | taxonomie, operátoři, historie, KB (+ řešení `kb`), seed hovory stejnou pipeline (analýza → maskování → index), známé clustery, šablona dne. Hotové položky přeskočí; hovory bez `turns` přeskočí |
| `eval hints` / `eval clusters` | kalibrace prahů, JSON do `report/`, návrh do `linka.yaml` na stdout |
| `bench [-n 128] [-concurrency 16] [-no-asr]` | propustnost pipeline, ASR, latence nápovědy → `report/bench.json` |
| `warm-qa -server URL -phase before\|after` | položí předepsané otázky (hero hovory, oba boti) a slije do `qa_cache.json` |
| `bundle -recording x.jsonl -server URL -out bundle/` | balíček pro ZÁZNAM: web, `cassette.jsonl`, `state.json`, `calls/`, `audio/`, `qa_cache.json` |
| `offline -bundle ./bundle [-listen 127.0.0.1:8700]` | statický server balíčku (bez sítě a GPU) |
| `fakemodels` | falešné modelové endpointy pro vývoj |

Křížové sestavení offline přehrávače: `GOOS=darwin GOARCH=arm64`, `GOOS=windows GOARCH=amd64`,
`GOOS=linux GOARCH=amd64` + `go build -o dist/linka-<os>-<arch> ./cmd/linka` (čisté Go, bez cgo).

## Postup natáčení kazety a balíčku

1. `serve -record recordings/demo-<datum>.jsonl`, reset z `/director`.
2. Před H1: `warm-qa -phase before -no-calls` (boti ještě nic nevědí).
3. Projít B0–B8, v B6 schválit runbook.
4. `warm-qa -phase after` (otázky na hero hovory + boti po schválení).
5. `bundle -recording … -out bundle/`; `serve` servíruje `bundle_dir` na `/replay/` pro „Přepnout na záznam".

## Architektura

- `internal/events` — sběrnice: monotónní `id` (pokračuje po restartu z tabulky `events`), log aktuálního
  runu v paměti pro `?since=`/`Last-Event-ID`, asynchronní zápis do `events`, kazeta (`Recorder`).
- `internal/scenario` — `Runner` (kroky, hodiny 1/s, dokončování šablony dne podle `st`, skok vpřed
  dokončí přeskočené hovory, reset = nový run) a `Hero` (řez zvuku, ASR v čase konce úseku, nápověda,
  `call.live_state` á 20 s, po konci pipeline).
- `internal/pipeline` — analýza (json_schema z kontraktu, T=0, seed 7, max 900 tokenů), maskování
  (regexy + PII z analýzy + karta zákazníka, skloňování jmen), index (souhrn + okna 6 replik s překryvem 1),
  clustery (klouzavý centroid), incident (agregáty ze SQL, čísla v textu LLM ověřená, jinak šablona;
  opakované `incident.detected` při změně počtu, nejvýš 1× za 30 s scénáře), runbook (≥ 2 vyřešené,
  nová verze po +3, max 3; kroky jen se zdroji), schválení → `solutions(runbook, verified)` + veřejný úryvek KB.
- `internal/assist` — živá nápověda bez LLM: posledních 60 slov zákazníka, skóre `cos · w_src · w_rec`,
  `tau_show` z konfigurace, max 2 karty, náhrada jen o +0,05.
- `internal/rag` — „Zeptej se hovoru" (odkazy `[sN]`, neplatné se odstraní) a dva boti
  (interní: hovory + KB + runbooky; zákaznický: jen veřejná KB a schválené runbooky). Top 6, při shodě novější.
- `internal/llm` — OpenAI klient, semafor 16 se třemi prioritami (interaktivní > po hovoru > dávka),
  timeout, jedno opakování, tělo chyby do logu.
- `internal/store` — veškeré SQL; `internal/db/migrations` — schéma (vše s `tenant_id`, scénář s `run_id`).

## Přístup

- `/api/director/*`: hlavička `X-Director-Key` = `LINKA_DIRECTOR_KEY`; bez nastaveného klíče jen z loopbacku.
- `/api/chat` a `/api/calls/{id}/ask`: z lokální sítě volně; přes veřejný tunel (hlavička `Cf-Connecting-Ip`)
  jen s klíčem režiséra, nebo `ask` s `X-Room` (+ volitelně `X-Session`) v limitech `/join`.
- `/api/join/ask`: `LINKA_ROOM_TOKEN`, publikum zapíná režisér (`/api/director/audience {enabled}`).

## Naměřené odchylky od plánu

- Řez zvuku: práh `-35 dB` z plánu na datové sadě nenajde žádné ticho (šum linky má špičky kolem −33 dB).
  Výchozí `audio.noise_db: -30`; řez pak sedí na repliky z `turns.json` (H1: 35 úseků na 28 replik).
