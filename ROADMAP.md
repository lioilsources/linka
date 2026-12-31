# ROADMAP — linka

Živé call centrum nad modely na L40S pro demo Immerse: Go backend + Postgres/pgvector + SvelteKit web v binárce.

Rozdíl mezi plánem a skutečným stavem k **31. 12. 2026**, ověřeno proti hlavní větvi repa. Co z repa ověřit nejde, je označené „neověřeno“.

## Stav

- Stav: hotové (demo 14.–15. 12., po freeze jen opravy)
- Poslední commit 2026-12-14

## Zbývá

- [ ] Doladit kontrakty: kde klient najde kazetu pro „Přepnout na záznam“ (web čeká balíček na `/replay/`) (`docs/web.md` „Otevřené body“)
- [ ] Kontrakt: `measured.bench` bez pevných polí (web čte `calls_per_hour`/`calls_per_h`); `/join` bez kanálu pro odpověď publiku; `story.beat` chybí ve vzorcích B5/B6 (`docs/web.md`)
- [ ] Další rozvoj po demu: žádný zapsaný plán; kontrakty jsou zmrazené, změna jen s Directorem ve dvou repech (`CLAUDE.md`)

## Poznámky

- Žádný zapsaný plán v repu (zdroj pravdy je plán mimo repo, `../Prompts/00-CALLCENTER_IMMERSE_PLAN.md`); repo nemá README

## Údržba

Po milníku odškrtni hotové, doplň nové a oprav datum. Podrobnosti patří do plánů, tady je jen výtah.
