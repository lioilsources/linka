# Linka — živé call centrum nad L40S (Immerse demo)

Zdroj pravdy: `../Prompts/00-CALLCENTER_IMMERSE_PLAN.md`. Odchylku nejdřív zapiš do plánu, pak programuj.
Odchylka od lang.md: žádná. UI texty česky, kód a komentáře anglicky.

## Pravidla (plán §16)
- Kontrakty v `contracts/` jsou zmrazené (pá 11. 12. 14:00). Mění se jen se souhlasem Directora a v obou repech naráz (`callcenter-synth/contracts/dataset.md` je kopie).
- Žádný nový model na GPU, žádné přepnutí profilu, žádná data mimo syntetiku.
- Žádné číslo v UI natvrdo: měřené hodnoty z událostí nebo `report/*.json`, cena z konfigurace.
- Nic z CDN (fonty, knihovny, ikony jsou ve `web/static`).
- Každá funkce končí průchodem scénáře v režimu ŽIVĚ i ZÁZNAM. Po každém dni nová kazeta.
- Po freeze (po 14. 12. 18:00) jen opravy chyb ze zkoušek.
- Žádné shell skripty: úlohy jsou podpříkazy `linka` (seed, serve, eval, bench, warm-qa, bundle, offline).

## Stack
- Go 1.26, stdlib `net/http`, `pgx` v5, `pgvector-go`, `golang-migrate`, `yaml.v3`. Bez frameworku.
- Postgres + pgvector v `deploy/compose.yaml`. Přesné vyhledávání (bez ANN indexu).
- Web: SvelteKit (Svelte 5) + adapter-static ve `web/`, build vložený do binárky přes `embed`. Grafy ECharts.
- Modely jen přes HTTP endpointy profilu B na L40S (`deploy/linka.yaml`, viz `INVENTORY.md`).

## Struktura
- `cmd/linka` — vstup a podpříkazy
- `internal/` — `config`, `db`, `store`, `events` (sběrnice, SSE, kazeta), `llm`, `asr`, `embed`, `audio`, `pipeline` (analýza, maskování, index, clustery, incident, runbook), `assist`, `rag`, `scenario` (režisér, hero), `seed`, `evalx`, `api`, `webui`, `fakemodels`
- Backend podrobně: `docs/backend.md`; web: `docs/web.md`; obsluha dema: `docs/demo.md`
- `web/` — SvelteKit; `src/lib/source` = `LiveSource` | `ReplaySource`, `src/lib/api` = HTTP | balíček
- `contracts/` — `events.md`, `api.md`, `dataset.md`, `analysis.schema.json`, `samples.jsonl`
- `deploy/` — `compose.yaml`, `linka.yaml`; `report/` — měření; `recordings/` — kazety (gitignore kromě vybraných)

## Gate před commitem
```
go vet ./... && go test ./...
cd web && npm run check && npm run build && npm test
```

## Vývoj
- Modely: ssh tunel na L40S (`ssh -N -L 8000:… <sandbox-host>`; skutečné adresy jen v `.env`), porty v `INVENTORY.md`. GPU okno jen přes `qctl` (okno `linka-*`, profil B).
- DB pro vývoj: Postgres v compose na L40S VM, tunel na 15432. Na M2 Docker neběží.
- Web do binárky: `cd web && npm run build`, pak `go run ./cmd/webdist` (bez `dev/`).
- Bez GPU okna: `bin/linka fakemodels` + samostatná DB. Integrační test: `LINKA_TEST_DB=<dsn> go test ./internal/seed` (DB se maže).
