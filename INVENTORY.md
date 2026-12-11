# Inventura sandboxu (plán §4)

Změřeno pá 11. 12. 2026 ráno, profil B přes `qctl` okno `linka-dev-1`.

| Položka | Zjištění |
|---|---|
| Chat | vLLM `:8000`, model `qwen3-30b-a3b` = Qwen3-30B-A3B-Instruct-2507-FP8, `max_model_len` 32768. Přímo, ne přes bránu (brána `ai-gateway :8080` + LiteLLM existuje pro demo 2, Linka ji nepotřebuje). |
| Thinking | Instruct-2507 thinking nemá → `chat_template_kwargs` neposílat, žádné `<think>`. |
| Strukturovaný výstup | `response_format: json_schema` funguje (malé schéma 0,9 s, 28 výstupních tokenů). Každé pole schématu omezit `maxItems` (MODEL_NOTES). `json_schema` brzdí dávku o ~40 % (xgrammar na 8 vCPU) → v dávce `seed` zvážit `json_object` + validace a opakování. |
| Embeddingy | vLLM `:8002`, `qwen3-embed` = Qwen3-Embedding-0.6B, **dim 1024**, `max_model_len` 8192. Dotaz s instrukcí `Instruct: <úloha>\nQuery: <text>`, dokument bez prefixu. |
| Whisper | speaches `:8001`, model `deepdml/faster-whisper-large-v3-turbo-ct2`. `GET /v1/models` vrací 500, přepis funguje. **Bez `prompt` se na krátkém úseku zacyklí** („dvojím dvojím …", 6 s). S `prompt` „Jiskra Mobil, WX-300, Vzdálená správa, Jiskra Doma" správně a za 0,75 s (8 s zvuku). `prompt` je proto povinný + filtr opakování (stejné slovo ≥ 4× za sebou → zahodit). `vad_filter=true` přijímá. |
| TTS | Piper `:8102` (CPU, kontejner `tts`), hlasy `piper-cs-kasandra-medium`, `piper-cs-jirka-medium`. „WX-300" čte jako „dvojvejks třista" → repliky mají mluvenou podobu `say` (kontrakt `dataset.md`). |
| DCGM | `:9400/metrics`: `DCGM_FI_DEV_GPU_UTIL`, `DCGM_FI_DEV_FB_USED`/`FB_FREE` (MiB), `DCGM_FI_DEV_POWER_USAGE` (W). |
| Paměť karty | profil B: 40,3 GB použito, **5,2 GB volno** (plán počítal s 3 GB rezervy). |
| Existující chatbot + RAG | V repu sandboxu žádný RAG chatbot s ingestem není (jen LiteLLM routing a UC32 RAG nad zákony, offline skripty). **Rozhodnutí B:** Linka má vlastní `/api/chat` nad stejným modelem a vlastním indexem. Jde o druhou implementaci. |
| Přepínač profilů | `qctl` (systemd user služba na VM) přepíná `50_vllm/switch.sh`. Zámek = `qctl` okno s profilem B po celou zkoušku a demo (okno se nepřeruší) + `touch /srv/work/queue/HOLD` před startem. Nikdy `switch.sh` ručně. |
| Síť | VM nemá veřejnou síťovku (jen OpenVPN), odchozí HTTPS funguje (Docker Hub, HF). Image `cloudflare/cloudflared:2026.7.3` na VM je → tunel technicky jde, **čeká na souhlas provozovatele sandboxu (D4)**. |
| Porty na VM | obsazené: 3000, 3001, 8000–8003, 8080, 8081, 8102, 8188, 9090, 9100, 9400. Linka `:8700`, Postgres `127.0.0.1:15432`. |
| Zdroje VM | 23 GB RAM (17 GB dostupných), `/srv` 105 GB volno, `/cold` 126 GB. ffmpeg a python3 na VM jsou; Go a Node ne (binárka se křížově sestaví na Macu). |
