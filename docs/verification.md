# Verifiche dell’incremento import-to-export

Eseguite il 10 dicembre 2026 su Linux x86_64, Docker, Go 1.25, Node 24, libvips 8.16.1. Nessuna prova fisica su stampante/taglierina.

## Build e test

| Verifica | Esito |
| --- | --- |
| `make test`: test Go engine/importer/server | Pass |
| `make test`: `npm ci && npm run check` | Pass |
| `docker compose build`: check + build Astro e binario Go CGO | Pass |
| `docker compose up -d --wait`: container non-root, read-only, volume persistente, healthcheck | Pass, porta locale 8088 |

La porta predefinita 8080 era già occupata sulla workstation; è stata usata `PORT=8088` in `.env` locale, non versionato. Nessun servizio preesistente è stato fermato. Il browser relay non era raggiungibile: verifica eseguita in Chromium gestito isolato, sull’app reale.

I test permanenti coprono quantità e paginazione 1/9/10/23, assenza di overlap/clipping, esclusioni/offset, duplex lungo/corto, coordinate pixel, allineamento maschere/alpha e polarità, metadata DPI, SVG fisico, hash manifest, cancellazione e pubblicazione atomica. L’importer copre naming/manifest, ordinamento naturale, duplicati, traversal, symlink, nested ZIP, ZIP64 e limiti. I test API coprono revision conflict, transazioni fallite, retro predefinito/override dopo riavvio, backup/ripristino, rifiuto export produzione e protezione Host/Origin.

Durante lo sviluppo il test di alpha ha rilevato una quantizzazione reale delle maschere: corretto il resampling separato di copertura e alpha. L’asserzione originale di uguaglianza pixel-per-pixel è rimasta invariata; il controllo mirato e la suite integrata finale passano.

## Workflow nel browser reale

1. Creato progetto dall’interfaccia e caricate nove carte geometriche originali.
2. Modificata quantità della prima carta a due; risposta PATCH revisione 3, dieci copie su due fogli.
3. Verificata anteprima retro, righelli, coordinate backend, pagina e tema chiaro.
4. Caricato dall’input file un vero ZIP con `card10.front.png`, `card10.back.png`, `card10.front.white.png`: assegnazioni corrette, nuova carta, modalità maschera `imported`, avvisi espliciti sul riuso degli artwork già presenti. Revisione 4, dieci carte uniche / undici copie.
5. Avviato export a 600 DPI dall’interfaccia; progresso SSE fino a completed e download ZIP dal link reale.
6. Verificati tema scuro e cambio lingua italiano/inglese.
7. Avviato secondo export e annullato tramite UI: stato `cancelled`, download rifiutato con HTTP 409. Un nuovo export dopo l’annullamento arriva a `completed`, stessa revisione immutabile.

Nessun errore JavaScript osservato nel flusso. Il browser registra `ERR_ABORTED` per lo stream SSE chiuso dall’interfaccia dopo cancellazione: chiusura attesa, non un export perso.

### Controllo indipendente del file scaricato

Un controllo temporaneo fuori dal repository ha aperto il ZIP, verificato gli SHA-256 e letto i chunk PNG con la libreria standard, senza usare il renderer dell’app per ricalcolare i risultati.

| Proprietà | Risultato osservato |
| --- | --- |
| ZIP scaricato | 6.557.067 byte |
| Fogli / occupazione | 2 / 9 + 2 copie |
| PNG allineati | 12, tutti 4961 × 7016 px |
| Densità PNG `pHYs` | 23622 × 23622 px/m, 600 DPI |
| Canali | RGBA artwork, grayscale 8-bit maschere |
| Hash file manifest | 23 verificati |
| SVG | 210 × 297 mm; 9 e 2 percorsi di taglio, nessuna guida/crocino |
| Maschera bianco importata: quartili orizzontali nel taglio | 63, 127, 191 / 255 |
| Retro predefinito e override | Entrambi nello snapshot, hash distinti |

## Persistenza e rete

Eseguito `docker compose restart studio && docker compose up -d --wait`: container nuovamente healthy. Il JSON completo del progetto prima/dopo riavvio è identico (revisione 4, dieci carte, quantità, default back e override). Anche il job completato resta disponibile e conserva la revisione 4. La pagina ricaricata riapre il progetto; nessuna risorsa esterna osservata nelle resource timing entries del browser.

## Screenshot

- [Fogli, retro e righelli — tema chiaro](screenshots/sheets-light.png)
- [Export completato — tema scuro](screenshots/export-dark.png)

## Limiti della prova

Non sostituisce una suite Playwright permanente, golden image estese, prove su altri sistemi/architetture o misure fisiche. Il PDF è un proof a risoluzione ridotta. Anteprima UI di posizioni/sorgenti, non compositing finale di bleed e maschere.

`npm audit` ha segnalato quattro voci moderate nella catena di build Astro/SVGO/css-select/css-what. Non sono incluse nel container runtime (nessun server Node); SVG/CSS non fidati non entrano nel build e gli upload SVG sono rifiutati. Non è stato applicato il downgrade maggiore proposto da `npm audit fix --force`. Aggiornamento compatibile tracciato in [HEP-26](https://linear.app/heph2/issue/HEP-26).

Crocini reali, scala/origine dentro Silhouette Studio, lettura foil, duplex fisico, accuratezza del taglio e import canali Omni restano **non verificati**. Vedi [hardware.md](hardware.md), HEP-23 e HEP-24.

## CI e immagine distribuita

La [prima CI GitHub](https://github.com/heph2/lorebound-print-studio/actions/runs/48526965151) sul codice `0748b61` ha concluso con successo sia `verify` sia `publish`. Il pull da GHCR con configurazione Docker vuota e senza credenziali è riuscito: l’immagine è pubblicamente scaricabile.

Immagine verificata: `ghcr.io/heph2/lorebound-print-studio@sha256:77ab1f57bf2ba06b328045e8324c28cc3d38fea6f00c00c65f80b74210c2453e`.

