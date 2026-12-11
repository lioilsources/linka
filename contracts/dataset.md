# Kontrakt: datová sada (callcenter-synth → linka seed)

Verze kontraktu: 1 (zmrazeno pá 11. 12. 2026). Změna jen se souhlasem Directora a v obou repech naráz.
Plán Immerse (mimo repo) §5.3, §6.

Všechny texty UTF-8, česky. JSON bez komentářů. Časy:
- `date` = `YYYY-MM-DD`, den D = **2026-12-15** (úterý), historie 2026-11-15 … 2026-12-14.
- `t_start` = vteřiny od půlnoci (celé číslo), `duration_s` celé vteřiny.
- Časy v hovoru (`t0`, `t1`) = vteřiny od začátku nahrávky, float na 2 desetinná místa.

## Strom

```
dataset/
  manifest.json
  taxonomy.json
  agents.json
  kb/KB-01.md …
  history/calls.jsonl.gz
  seed/calls.jsonl.gz
  day/calls.jsonl
  day/audio/<id>.wav | .mp3 | .peaks.json | .turns.json
  scenario.yaml
  eval/hints.jsonl
```

## manifest.json

```json
{"contract": 1, "version": "2026-12-11.1", "seed": 7, "brand": "Jiskra Mobil",
 "day": "2026-12-15", "created": "2026-12-11T18:00:00+01:00",
 "counts": {"history": 54000, "seed": 600, "day": 320, "day_audio": 7, "kb": 24},
 "models": {"llm": "qwen3-30b-a3b", "tts": "piper-cs | pocket-tts-czech | human"},
 "throughput": {"seed_calls_per_h": 0, "gen_tokens_per_s": 0, "wall_s": 0},
 "attribution": ["…např. Pocket TTS Czech, korpus ParCzech4Speech, CC-BY 4.0"]}
```

## taxonomy.json

```json
{"topics": [
   {"id": "internet_porucha", "label": "Domácí internet – porucha", "share": 0.11, "aht_median_s": 380,
    "issues": [{"key": "internet_porucha/restart", "label": "Výpadek, pomůže restart modemu"}]}],
 "qa_items": [{"id": "greeting", "label": "Pozdrav a představení"}, …],
 "regions": [{"id": "praha", "label": "Hlavní město Praha", "weight": 0.127}, …],
 "devices": [{"id": "WX-300", "label": "Modem WX-300", "kind": "modem"}, …],
 "tariffs": [{"id": "jiskra-neon", "label": "Neon"}, …],
 "incidents": [{"key": "A", "topic": "internet_porucha", "label": "WX-300 po firmwaru 3.2.1"},
               {"key": "B", "topic": "vyuctovani", "label": "Dvojí stržení inkasa"}]}
```

Pevné `topics[].id` (12): `vyuctovani`, `tarif`, `roaming`, `sim_esim`, `prenos_cisla`,
`internet_porucha`, `sit_pokryti`, `tv`, `zarizeni_reklamace`, `smlouva_vypoved`,
`upominky_blokace`, `ostatni`. Každé téma 2–5 `issues`; `issues[].key` = `<topic>/<slug>`.
Pevné `qa_items[].id`: `greeting`, `identity_check`, `empathy`, `clear_steps`, `recap`, `closing`.

`cluster_key` hovoru je `issues[].key`, u incidentu `"A"` nebo `"B"`.

## agents.json

```json
[{"id": "a01", "name": "Jana Kolářová", "short": "Jana K.", "team": "Domácnosti", "voice_id": "f1"}]
```
12 operátorů, `id` `a01`–`a12`. Hero: H1 vede Jana K., H2 Petr (oba z tohoto seznamu).

## kb/*.md

```markdown
---
id: KB-07
title: Internet nefunguje – základní postup
topic: internet_porucha
audience: internal        # internal | public
cluster_keys: [internet_porucha/restart]
steps:
  - Ověřte stav kontrolek na modemu.
  - …
---
Text článku v Markdownu.
```
`steps` (3–6 kroků, rozkazovací způsob) slouží jako kroky nápovědy. K incidentu A ani B **žádný** článek.

## Řádek hovoru (společný tvar)

```json
{"id": "c-00412", "date": "2026-12-15", "t_start": 50700, "duration_s": 158, "agent_id": "a03",
 "customer": {"name": "…", "customer_no": "81234567", "region": "praha", "device": "WX-300",
              "firmware": "3.2.1", "tariff": "jiskra-neon", "phone": "+420 199 0xx xxx",
              "birth_date": "1984-03-02", "address": "…"},
 "topic": "internet_porucha", "incident": "A", "phase": "pre_fix",
 "resolved": true, "resolution_type": "fixed_on_call",
 "sentiment": {"start": -1, "end": 1},
 "truth": {"issue_signature": "…", "steps": ["…"], "cluster_key": "A"},
 "turns": [{"speaker": "agent", "text": "…"}, {"speaker": "customer", "text": "…"}],
 "audio": null, "hero": null, "questions": []}
```

- `history/calls.jsonl.gz`: jen `id, date, t_start, duration_s, agent_id, topic, region, device, resolved, incident` (bez přepisu a zákazníka). `id` = `h-NNNNNN`.
- `seed/calls.jsonl.gz`: plný tvar, `incident: null`, `phase: null`, `audio: null`, `id` = `s-NNNNN`, `date` z historie.
- `day/calls.jsonl`: plný tvar, `date` = den D, `id` = `c-NNNNN`, seřazeno podle `t_start`.
  - `incident`: `null | "A" | "B"`; `phase`: `null | "pre_fix" | "post_hint" | "post_runbook"` (jen u incidentu).
  - `audio`: `"day/audio/c-00412.wav"` u hovorů se zvukem, jinak `null`. Ostatní soubory zvuku mají stejný kmen.
  - `hero`: `"H1"`…`"H5"` nebo `null`. `questions`: 4 otázky u hero, u ostatních se zvukem 0–4.
- `resolution_type`: `fixed_on_call | escalated | callback | unresolved | info_only`.
- `turns[].say` (volitelné): mluvená podoba pro TTS, když se liší od `text` (Piper čte „WX-300" jako „dvojvejks"; čísla slovy). `text` je psaná podoba a ground truth pro srovnání přepisu.
- `customer.device`, `firmware`, `tariff` mohou být `null`. Telefon vždy z neúčastnického rozsahu.

## day/audio

- `<id>.wav`: stereo, 16 kHz, PCM s16, levý kanál operátor, pravý zákazník, telefonní zkreslení (§6.3).
- `<id>.mp3`: totéž, 64 kb/s stereo.
- `<id>.peaks.json`: `{"rate": 20, "duration_s": 158.4, "agent": [0.0 … 1.0], "customer": [ … ]}` (špička |amplitudy| po 50 ms, normalizováno na max hovoru).
- `<id>.turns.json`: `[{"seq": 1, "speaker": "agent", "t0": 0.60, "t1": 4.12, "text": "…"}]` (skutečné časy replik; jen pro vyhodnocení, ne vstup pipeline).

## scenario.yaml

```yaml
day: 2026-12-15
beats:
  - id: B0
    title: Klid
    kind: fast          # fast = zrychlené hodiny, realtime = hovor v reálném čase, static = hodiny stojí
    st_from: 48600      # 13:30
    st_to: 50400        # 14:00
    wall_s: 30
    note: "Zeptej se zákaznického chatbota: Nejde mi internet, modem bliká oranžově."
  - id: B1
    title: Hovor H1
    kind: realtime
    call: c-00412
    st_from: 50700
  …
```
Kroky B0–B8 podle plánu §10. Volitelný klíč `heroes` (kontrakt 1.1):
`heroes: {H1: {call: c-00478, st_from: 50700, st_to: 50878}, …}` — mapa hero → hovor a jeho časy. `realtime` krok má `call` a hodiny běží 1× od `st_from` do konce hovoru.

## eval/hints.jsonl

```json
{"id": "e-001", "call": "c-00433", "query": "posledních ~60 slov zákazníka do bodu, kdy zazní problém",
 "expected_cluster_key": "A"}
```
`expected_cluster_key` = `cluster_key` správného řešení, nebo `null` (žádná nápověda se nemá ukázat).
Incidentní hovory dne mimo hero + 100 běžných (dotazy z hovorů dne i seedu).
