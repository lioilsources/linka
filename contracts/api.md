# Kontrakt: HTTP API (backend ↔ web)

Verze 1.1. Plán §5.5, §7.5. Port 8700. JSON, UTF-8. Chyby: `{"error": "…"}` se stavovým kódem.
V režimu ZÁZNAM čte web tytéž tvary ze statických souborů balíčku (sloupec „Balíček").

| Metoda a cesta | Balíček | Tělo / odpověď |
|---|---|---|
| `GET /api/events?since=` | `cassette.jsonl` | SSE, viz `events.md` |
| `GET /api/state` | `state.json` | `State` níže |
| `GET /api/calls/{id}` | `calls/<id>.json` | `CallDetail` |
| `GET /api/calls?cluster=&topic=&limit=` | — (v záznamu filtruje web ze stavu) | `[CallRow]` |
| `POST /api/calls/{id}/ask` | `qa_cache.json` | `{question, scope:"call\|all"}` → SSE odpovědi |
| `POST /api/chat` | `qa_cache.json` | `{bot:"internal\|customer", messages:[{role,content}]}` → SSE odpovědi |
| `GET /api/runbooks/{id}` | ze stavu událostí | `Runbook` (= data `runbook.drafted` + `approved_by`) |
| `POST /api/runbooks/{id}/approve` | jen živě | `{by}` → `204`; pošle `runbook.approved` |
| `POST /api/director/beat` | jen živě | `{index}` nebo `{delta:+1\|-1}`, hlavička `X-Director-Key` |
| `POST /api/director/reset` | jen živě | nový run, do 5 s |
| `POST /api/director/audience` | jen živě | `{enabled:bool}` nebo `{qid, action:"show\|hide\|answer"}` |
| `POST /api/director/replay` | jen živě | „Přepnout na záznam": broadcast `story.beat` s `mode:"replay"` |
| `POST /api/join/ask` | jen živě | `{room, session, text}` → `{qid}` |
| `GET /audio/{id}.mp3`, `/audio/{id}.peaks.json` | `audio/…` | Range podporován |
| `GET /replay/…` | — | balíček aktuální kazety (`cassette.jsonl`, `state.json`, `calls/`, `qa_cache.json`, `audio/`) pro „Přepnout na záznam" |
| `GET /healthz` | — | `{llm, asr, embed, db, gpu: "ok\|down", detail:{…}}` |

## State

```json
{"tenant": "jiskra", "run": 7, "mode": "live", "brand": "Jiskra Mobil", "day": "2026-12-15",
 "beats": [{"index": 0, "id": "B0", "title": "Klid", "kind": "fast", "st_from": 48600, "st_to": 50400, "wall_s": 30, "call": null, "note": "…"}],
 "taxonomy": {…taxonomy.json…}, "agents": [{"id","name","short","team"}],
 "baseline": {"bucket_s": 300, "buckets": [{"st": 48600, "p10": 9, "p50": 11, "p90": 14}],
              "topic_share": {"internet_porucha": 0.11}, "aht_s": {"internet_porucha": 380},
              "incident_aht_model_s": {"pre_fix": 420, "post_hint": 120, "post_runbook": 90}},
 "measured": {"bench": {…report/bench.json…} | null, "hints_eval": {…} | null, "seed_eval": {…} | null},
 "config": {"gpu_price_czk_per_hour": 55, "tau_show": 0.62, "join_url": "https://…/join?room=…" | null,
            "live_questions": true},
 "attribution": ["…"]}
```

## CallDetail

```json
{"id": "c-00412", "hero": "H1", "agent": {"id": "a01", "name": "…", "short": "Jana K."},
 "customer": {…}, "t_start": 50700, "duration_s": 158.4, "source": "live",
 "audio": {"mp3": "/audio/c-00412.mp3", "peaks": "/audio/c-00412.peaks.json"},
 "segments": [{"seq": 1, "speaker": "agent", "t0": 0.6, "t1": 4.1, "text": "…"}],
 "masked_segments": [{"seq": 1, "speaker": "agent", "t0": 0.6, "t1": 4.1, "text": "… [JMÉNO] …"}],
 "analysis": {…analysis.schema.json…} | null, "analysis_latency_ms": 2100,
 "questions": ["Jaký modem zákazník má?", "…"], "cluster_id": "cl-A1", "solution_id": "sol-…"}
```

`CallRow`: `{id, t_start, duration_s, topic, resolved, agent_short, cluster_id, source, has_audio}`.

## SSE odpovědi (ask, chat)

```
event: token      data: {"text": "Zákazník "}
event: citations  data: {"items": [{"ref": "s12", "kind": "segment", "call": "c-00412", "seq": 12, "t0": 41.2},
                                   {"ref": "H-c-00412", "kind": "call", "call": "c-00412", "title": "…", "verified": false},
                                   {"ref": "RB-1", "kind": "runbook", "title": "…", "verified": true},
                                   {"ref": "KB-07", "kind": "kb", "title": "…"}]}
event: done       data: {"answer": "<vyčištěná odpověď s platnými odkazy>", "ms": 1840, "ttft_ms": 210, "tokens_out": 96}
event: error      data: {"error": "…"}
```
Odkazy v textu: `[s12]` (replika), `[H-c-00412]`, `[RB-1]`, `[KB-07]`. Server neplatné odkazy odstraní a pošle
vyčištěný text v `done.answer`; web po `done` nahradí průběžný text tímto.

## qa_cache.json (balíček)

```json
{"call:c-00412:Jaký modem zákazník má?": {"tokens": [{"t_ms": 210, "text": "Zákazník "}], "citations": {…}, "done": {…}},
 "all:-:…": {…},
 "bot:internal:before:Nejde mi internet, modem bliká oranžově.": {…},
 "bot:customer:after:…": {…}}
```
Klíč: `call:<id>:<otázka>`, `all:-:<otázka>`, `bot:<internal|customer>:<before|after>:<otázka>`.
`before` = před koncem H1 (interní) / před schválením runbooku (zákaznický), `after` = po.

## Doplňky 1.1

- **`measured.bench`** = obsah `report/bench.json`: `{"calls_per_hour", "audio_s_per_gpu_s", "gen_tokens_per_s", "index_p50_ms", "index_p95_ms", "hint_first_p50_ms", "concurrency", "measured_at"}`.
- **Publikum:** `POST /api/calls/{id}/ask` přijme místo `X-Director-Key` i hlavičku `X-Room: <token místnosti>`; pak platí limity `/join` (300 znaků, 1 za 5 s, 20 na relaci, 8 souběžně) a jen `scope: call`.
- Build webu do binárky a balíčku **bez** `dev/` (vývojová data).
