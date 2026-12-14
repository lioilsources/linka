# Demo — postup na sále

Scénář B0–B8 je v plánu (§10). Tady je jen obsluha.

## Co běží na sandboxu

- **GPU okno** `linka-demo` (profil B) běží do út 15. 12. 20:00. Fronta je v HOLD, takže se profil nepřepne.
  Ověření: `qctl ls` ukáže `running linka-demo`.
- **Demo server** `linka serve` poslouchá jen na loopbacku `127.0.0.1:8700` a nahrává kazetu do `recordings/`.
  Restart znamená nový run od B0: `bash run/demo/serve.sh` v pracovním adresáři na sandboxu.
- **Klíč režiséra** je v `run/demo/key` na sandboxu (gitignore, nikam se nekopíruje).
- **Balíček pro ZÁZNAM** je `bundle/` vedle binárky. Server ho servíruje na `/replay/` pro „Přepnout na záznam“.

## Notebook prezentujícího

1. Tunel: `ssh -N -L 8700:127.0.0.1:8700 <sandbox>`.
2. Otevřít `http://localhost:8700/director`, vložit klíč režiséra, **Reset**.
3. Otevřít `http://localhost:8700/`, kliknout na **Zapnout zvuk** a zapnout celou obrazovku.

## Klávesy (hlavní obrazovka)

| Klávesa | Co udělá |
|---|---|
| mezerník | další krok scénáře |
| ← / Backspace | předchozí krok |
| R | **přepnout na záznam** (naváže od aktuálního kroku do 3 s) |
| P | pauza / pokračovat |
| 1–5 | pohled: Poslechni, Zeptej se, Zhodnocení, Co se stalo potom, Velký obraz |

V B6 (Vlna) se objeví postup RB-1. Schvaluje se tlačítkem na kartě postupu.

## Záloha bez sítě

Balíček `bundle/` (≈ 10 MB) a binárka pro notebook:

```
GOOS=darwin GOARCH=arm64 go build -o dist/linka-darwin-arm64 ./cmd/linka
dist/linka-darwin-arm64 offline -bundle ./bundle -listen 127.0.0.1:8700
```

Pak `http://127.0.0.1:8700/`, režim ZÁZNAM. Kroky přepíná lišta dole nebo mezerník.

## Kontrola před startem

- `curl localhost:8700/healthz` vrátí `ok` u llm, asr, embed, db a gpu.
- `qctl ls` ukáže `running linka-demo` a soubor HOLD existuje.
- V režimu ZÁZNAM jde zvuk do sálu.
- Balíček je na disku notebooku a `offline` se spustí.
