# Linka — měření (call centrum, živé demo)

Všechna čísla jsou změřená na jedné kartě **NVIDIA L40S** s modely profilu B, na **syntetických datech** fiktivního operátora Jiskra Mobil. Na skutečných hovorech budou některá čísla horší, hlavně přepis řeči.

**Modely:**
- Analýza: Qwen3-30B-A3B-Instruct-2507-FP8 přes vLLM.
- Embeddingy: Qwen3-Embedding-0.6B (1 024 dimenzí).
- Přepis: Whisper large-v3-turbo.

Každé číslo má zdrojový JSON v tomto adresáři a příkaz, kterým vzniklo.

## Shrnutí pro pitch

| Co | Hodnota | Zdroj |
|---|---|---|
| Hovory za hodinu na jednu kartu, celý hovor včetně přepisu řeči | **210** | `bench.json` → `calls_per_hour_with_asr` |
| z toho jen analýza textu (shrnutí, téma, kroky, maskování, index) | 2 604 hovorů/h | `bench.json` → `calls_per_hour` |
| Cena za hovor při 55 Kč/h za kartu (hodnota z decku, k potvrzení) | **≈ 0,26 Kč** | 55 ÷ 210 |
| Přepis řeči: kolik vteřin zvuku zpracuje vteřina GPU | 23,9 | `bench.json` → `audio_s_per_gpu_s` |
| Chybovost přepisu (WER) proti scénáři, 5 hovorů | 13,9 % | `bench.json` → `asr_wer` |
| Shoda tématu hovoru s ground truth (600 hovorů) | 76,5 % | `seed_eval.json` |
| Shoda příznaku „vyřešeno“ s ground truth (600 hovorů) | 84,8 % | `seed_eval.json` |
| Přesnost první karty nápovědy při prahu 0,73 | 90,2 % | `hints_eval.json` |
| Pokrytí nápovědou při prahu 0,73 | 34 % dotazů | `hints_eval.json` |
| Čas do první nápovědy (vyhledání v indexu) | p50 11 ms | `bench.json` → `hint_first_p50_ms` |
| Od konce hovoru po zařazení do znalostí, jeden hovor | p50 6,7 s | `bench.json` → `index_single_p50_ms` |
| Totéž při plném souběhu 16 hovorů | p50 19,6 s, p95 22,9 s | `bench.json` → `index_p50_ms`, `index_p95_ms` |
| Generované tokeny za vteřinu při souběhu | 562 | `bench.json` → `gen_tokens_per_s` |

## Živý běh scénáře (finální kazeta `recordings/demo-20261214.jsonl`, po 14. 12.)

- **Přepis úseku řeči:** p50 274 ms, p95 358 ms (50 úseků).
- **H1:** analýza je hotová 5,5 s po konci hovoru, zařazení do znalostí 5,5 s po konci.
- **H2:** jako první kartu dostal řešení z H1 se shodou 0,89 („Vyřešila Jana K. před chvílí“). Nápověda se našla za 37 ms. Analýza i zařazení do znalostí byly hotové 4,2 s po konci hovoru.
- **Incident A** (modem WX-300, FW 3.2.1) byl detekován ve vlně (krok 6) po 5 hovorech. Všechny hovory jsou ze stejného zařízení a firmwaru.
- **Postup RB-1** vznikl 59 s scénářového času po detekci a byl schválen ještě ve vlně.
- **Kratší hovory** u incidentu: 6:58 bez pomoci → 2:02 s nápovědou → 1:19 s postupem. Jde o modelový dopad na syntetických datech.
- **Zkoušky:** dopoledne proběhly 4 průchody. Postup RB-1 vznikal pozdě a navíc vznikaly postupy i pro malé clustery. Opraveno: postup se zakládá jen pro cluster s incidentem a stačí k tomu první vyřešený hovor.

## Poznámky k číslům

- **Kapacita s přepisem je konzervativní.** Počítá přepis a analýzu za sebou: 1 / (1/2 604 + 377 s / (23,9 × 3 600)). Přepis řeči se měří jen na 5 nahraných hovorech (527 s zvuku) a s 8 souběžnými požadavky. Skutečná kapacita karty může být vyšší.
- **WER** srovnává přepis s psaným scénářem. Část chyb jsou jen jiné zápisy téhož, například „27“ proti „dvacet sedm“ nebo „WX-300“ proti mluvené podobě. Zvuk je syntetický (Piper TTS), takže na skutečných hovorech bude chybovost vyšší.
- **Shodu s ground truth** změřil seed 13. 12. na 600 hovorech, ještě před úpravou promptu pro `issue_signature`. Téma ani příznak vyřešení se tou úpravou neměnily.
- **Clustery** (`clusters_eval.json`): při prahu 0,80 je přesnost párů 0,89, úplnost 0,81 a čistota clusteru incidentu A 0,95. Pravidlo evaluace (A tvoří nový cluster s ≥ 80 % hovorů) žádný práh nesplnil. Při 0,80 ale incident A ve scénáři živě vznikne a je detekován, a proto zůstává `tau_cluster 0.80`.

## Jak čísla vyrobit znovu

```
linka seed -workers 32          # seed_eval.json (analýza 600 hovorů, shoda s ground truth)
linka eval hints                # hints_eval.json (práh nápovědy)
linka eval clusters             # clusters_eval.json (práh clusterů)
linka bench                     # bench.json (propustnost, latence, přepis a WER)
linka serve -record x.jsonl     # živý běh s kazetou
```
