# Kontrakt: události (backend → web, živě i ze záznamu)

Verze 1.1. Plán §5.1–5.2, §7.5, §8.4. Vzorky: `samples.jsonl` (validují je testy v Go i TS).

## Obálka

```json
{"id": 1842, "run": 7, "ts": "2026-12-15T13:05:12.431Z", "st": 50712.4,
 "beat": "B1", "type": "transcript.segment", "call": "c-00412", "data": {}}
```

| Pole | Typ | Význam |
|---|---|---|
| `id` | int | monotónní v rámci serveru (SSE `id:`, `Last-Event-ID`) |
| `run` | int | běh dema; reset = nový run, klient zahodí stav |
| `ts` | RFC 3339 ms | skutečný čas |
| `st` | float | čas scénáře, vteřiny od půlnoci dne D |
| `beat` | string | aktuální krok `B0`…`B8` |
| `type` | string | viz tabulka |
| `call` | string? | id hovoru, jinak vynechat |
| `data` | object | podle typu |

SSE: `event: <type>`, `id: <id>`, `data: <celá obálka JSON>`. `GET /api/events?since=<id>` pošle vše
po `id` v aktuálním runu (bez `since` = od začátku runu), pak živě. Keep-alive komentář á 15 s.

## Typy

Časy v `data` jsou vteřiny od začátku hovoru (`t0`, `t1`), `ms` milisekundy, `st` čas scénáře.

| Typ | `data` |
|---|---|
| `story.beat` | `{index:int, id:"B1", title, kind:"fast\|realtime\|static", mode:"live\|replay", call?:string}` |
| `clock.tick` | `{st:float, speed:float}` — 1× za skutečnou vteřinu |
| `call.started` | `{agent:{id,name,short}, customer:{name,customer_no,region,device,firmware,tariff}, hero:string\|null, audio:{mp3,peaks}\|null, topic_hint:null}` |
| `transcript.segment` | `{seq:int, speaker:"agent\|customer", t0, t1, text, asr_ms:int}` |
| `assist.hint` | `{hint_id, solution_id, source:"call\|runbook\|kb", verified:bool, title, steps:[string], source_call:string\|null, agent_name:string\|null, age_s:int\|null, score:float, replaces:string\|null, ms:int}` |
| `call.live_state` | `{topic, issue_signature, sentiment:int(-2..2)}` |
| `call.ended` | `{duration_s:float}` |
| `pipeline.stage` | `{stage:"asr\|analysis\|mask\|index\|cluster\|runbook", status:"start\|done", ms:int, tokens_in:int, tokens_out:int}` |
| `call.analyzed` | `{analysis:<analysis.schema.json>, latency_ms:int}` |
| `rag.indexed` | `{chunks:int, solution_id:string\|null, ms_from_call_end:int}` |
| `call.completed` | `{topic, cluster_id, resolved:bool, aht_s:int, region, device, firmware, sentiment_end:int, incident:"A"\|"B"\|null, phase, source:"live\|batch", st_end:float}` |
| `cluster.updated` | `{cluster_id, label, count:int, resolved_count:int, status:"known\|emerging"}` |
| `incident.detected` | `{incident_id, cluster_id, title, explanation, affected:{device, firmware, regions:[string], device_share:float, firmware_share:float}, first_seen_st:float, count:int}` |
| `runbook.drafted` | `{runbook_id:"RB-1", version:int, cluster_id, title, applies_when:[string], steps:[{text, sources:[call_id]}], verify, escalate_when, customer_message}` |
| `runbook.approved` | `{runbook_id, version:int, by:string}` |
| `gpu.sample` | `{util:float(0..100), mem_used_gb:float, mem_total_gb:float, power_w:float}` — á 2 s |
| `audience.question` | `{qid, text, session, status:"queued\|shown\|answered"}` |
| `bot.deflected` | `{cluster_id, count:int}` — modelová událost |
| `metrics.snapshot` | `{processed_live:int, processed_batch:int, index_p50_ms:int, index_p95_ms:int, hint_p50_ms:int}` — po každém `rag.indexed` |

Pravidla:
- `call.completed` pro hovory na pozadí: `source: "batch"`, bez předchozích událostí hovoru.
- `cluster_id` je stabilní řetězec (`cl-A1`, `cl-internet_porucha-restart` …), `label` lidský.
- `runbook.drafted` s vyšší `version` nahrazuje předchozí.
- `incident.detected` se stejným `incident_id` se posílá znovu při změně počtu (nejvýš 1× za 30 s scénáře); klient nahradí kartu. `explanation` musí odpovídat novému `count`.
- Backend posílá `story.beat` při **každé** změně kroku (i reset → B0); web se řídí jen jím, ne polem `beat` v obálce.
- Klient ignoruje neznámé typy (dopředná kompatibilita).

## Kazeta (záznam)

`recordings/<název>.jsonl`: první řádek hlavička `{"kind":"cassette","version":1,"run":7,"created":"…"}`,
pak obálky v pořadí, každá navíc s `"wall_ms"` (ms od začátku záznamu). ReplaySource časuje
podle `wall_ms` uvnitř kroku; u `realtime` kroku podle `audio.currentTime` (`t1` segmentu).
