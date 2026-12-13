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


## DPI personalizzati e identità ufficiale

Verificato l’incremento successivo con test mirati `go test ./internal/engine ./internal/server`, controllo Astro/TypeScript (zero errori/warning), build Docker e container healthy. La suite copre l’intero intervallo DPI 72–1200, il confine del canvas dopo arrotondamento, geometria fisica invariata, metadati e maschere su export piccoli a DPI elevati, persistenza/backup a 900 DPI e rifiuto delle impostazioni fuori limite senza cambiare revisione.

Nel browser reale sono stati salvati prima **900**, poi **1200 DPI**, tramite Invio e uscita dal campo. Il canvas indicato è 9921×14031; il tentativo di impostare 1201 non modifica il progetto (DPI salvati 1200, revisione invariata). Esportato e scaricato un A4 con nove carte, retro condiviso, bianco derivato dall’alpha, vernice importata e copertura piena.

| Proprietà | Risultato osservato |
| --- | --- |
| DPI / canvas di tutti i sei PNG | 1200 / 9921 × 14031 px |
| Metadati `pHYs` | 47244 × 47244 px/m |
| ZIP / hash verificati | 16.134.679 byte / 12 SHA-256 |
| Geometria | 9 carte 63×88 mm; SVG A4 210×297 mm |
| Campione artwork / bianco nella stessa coordinata | RGBA [63,71,122,255] / copertura 255 |
| Picco RAM cgroup / limite Docker | 1.211.539.456 / 2.147.483.648 byte |

Il picco riguarda questa prova con gli esempi geometrici, non un massimo garantito per qualunque artwork. `GOMEMLIMIT=1GiB` gestisce l’heap Go; restano i limiti di 150 MP/canvas e 50 MP/sorgente ricampionata. Non sono stati ridotti automaticamente DPI o dimensioni.

Wordmark e simbolo sono stati confrontati con i file ufficiali dello storefront Lorebound e con i file HTTP effettivamente serviti dal container: hash identici. Provenienza: `lorebound/docs/design-system.md` e §5 di `lorebound/apps/etsy-storefront/ASSET_PROMPTS.md`, identità corrente fornita dall’utente.

| Asset | SHA-256 |
| --- | --- |
| `lorebound-wordmark-black-transparent.png` | `e89202c85e64ab1ce4d15d71bef7080a3a3fc751b696b990c774e4a0a9c6125c` |
| `lorebound-symbol.png` | `f6373eb09975e8d65cbc875651757c24886b9fe9342fff2813673537a0d14fc4` |

Verificati wordmark caricati, favicon ufficiale, modalità chiara/scura e assenza di errori browser. Screenshot aggiornati: [Impostazioni a 1200 DPI, chiaro](screenshots/settings-1200-light.png) · [scuro](screenshots/settings-1200-dark.png).


## Guida multistrato e riferimento Cameo

Verificati `TestDraftBundle`, controllo Astro/TypeScript (zero errori/warning), build Docker e avvio healthy. Nell’app reale è stata aperta la sezione **Come si stampano i layer?** dell’editor carte, verificata anche in inglese e senza errori browser. Un nuovo export è stato generato e scaricato; il suo `README.txt` contiene la procedura per canali, la distinzione tra copertura/passate/densità, il riferimento a Print by grayscale di xTool Studio 1.11 e l’avvertenza sui target di misura.

Le fonti ufficiali citate nel README e in `hardware.md` documentano la funzione del software, non una prova della stampante dell’operatore. Nessun test fisico eseguito. Per i crocini esatti restano necessari PDF A4 con soli crocini, screenshot delle impostazioni e zone di esclusione del template reale; nessuna dimensione è stata ricavata per approssimazione da un’immagine del manuale.


## Crocini dal PDF reale — 11 dicembre 2026

Ricevuto `cameo-a5-marks.pdf`, SHA-256 `87c56d0e4cdb1d285e149448cd451a525185bcf27d5043eb7bea18c56b641ced`: pagina A4 effettiva 210,015670×297,010681 mm. Analizzato con pypdf; contiene due JPEG, non vettori. Ritagli PNG conservano i pixel RGB decodificati; trasformazioni e crop sono nel profilo versionato, insieme al PDF originale.

Verificati `go test ./internal/registration ./internal/engine ./internal/server`, controllo Astro/TypeScript senza errori/warning, build Docker e container healthy sulla porta 8088. Le regressioni coprono selezione sconosciuta/formato incompatibile, collisioni del bleed, quantità e paginazione, esclusioni fronte/retro distinte, patch fisse rispetto agli offset, canali e bordi a 72/300/450/600/900/1200 DPI, provenienza nel pacchetto e allowlist dei file pubblici.

Nell’app reale, Chromium gestito: creato progetto con nove esempi; impostati 300 DPI, selezionato riferimento, verificato blocco dimensioni. Rimozione del riferimento rende nuovamente modificabile il formato; riselezione ripristina quello del PDF. Controlli italiani/inglesi, anteprima dei tre canali e fronte/retro esercitati. Il layout mostra sei slot e due fogli, senza ridurre le carte. Export avviato dall’interfaccia, completato via SSE; guida finale di esportazione verificata dopo il deploy. Nessun errore browser osservato.

Un controllo temporaneo indipendente ha scaricato il pacchetto, rasterizzato il PDF originale con PyMuPDF e confrontato i crocini a soglia 128: tutti i bordi differiscono al massimo di **un pixel a 300 DPI**; nessuna differenza di forma si estende oltre un pixel dal riferimento. Questo misura il ricampionamento raster, non la precisione della macchina; non è una promessa di identità pixel-per-pixel fra motori PDF diversi.

| Proprietà | Risultato osservato |
| --- | --- |
| Fogli / copie | 2 / 6 + 3 |
| PNG allineati | 12, tutti 2481×3508 px a 300 DPI |
| Patch fronte-colore | Opache, forme originali alla posizione del riferimento |
| Patch fronte-bianco / vernice | Intera patch 255 / 0 |
| Retro del progetto di prova, senza artwork | Colore trasparente, maschere a zero; nessun crocino aggiunto |
| Hash manifest | 28 SHA-256 verificati |
| PDF di riferimento nel ZIP | Identico byte-per-byte a quello fornito |
| File API sconosciuti e metadata non pubblici | HTTP 404 |
| Layout con ID sconosciuto o formato modificato | HTTP 400 |

Screenshot reali: [selettore e dimensioni fisse](screenshots/cameo-reference-settings.png) · [foglio con crocini originali](screenshots/cameo-reference-sheets.png).

Restano mancanti screenshot delle zone tratteggiate/impostazioni Studio e prove fisiche di sensore, import SVG, taglio e duplex. Il profilo rimane `verified:false`, l’export `draft:true`. Le sezioni precedenti documentano gli incrementi storici prima della ricezione di questo PDF.

## Pubblicazione OCI e CLI — 11 dicembre 2026

La [CI 48844935882](https://github.com/heph2/lorebound-print-studio/actions/runs/48844935882) ha completato test Go, controlli frontend, build native AMD64/ARM64 e pubblicazione del manifest multiarch. Verificato il manifest `sha256:36d04193ff044e721799b914860665a7dbab3544a4c2d0ff5b15593d0f50ec48`, sorgente `6dfda43`, e il pull effettivo su Gengar ARM64.

Il flake NixOS Gengar è stato valutato, costruito sull’host e attivato. Il confronto delle closure mostrava soltanto aggiunte di Studio, credenziali cifrate e cloudflared: nessuna modifica al vecchio stack/Caddy. Dopo l’attivazione entrambi i nuovi servizi erano attivi, il container healthy su `127.0.0.1:8081` e `/api/health` rispondeva `ok`. Il backend del negozio, PostgreSQL e Redis sono rimasti healthy con la stessa precedente uptime; `api.lorebound.shop/health` rispondeva `OK`.

Creati applicazione Access, allowlist dei tre indirizzi richiesti, login One-time PIN e tunnel dedicato con controllo JWT/audience all’origine. Nessuna policy bypass e nessuna nuova porta web pubblica. Il DNS CNAME è stato importato nello stato OpenTofu esistente. Cloudflare riporta il tunnel `healthy`; richieste anonime a Studio/API vengono redirette al login Access. Nel browser reale verificata visivamente la pagina email “Log in to Lorebound Print Studio”. Invio e ricezione del codice email e sessione interattiva autorizzata non sono stati automatizzati.

CLI esercitata come programma locale contro l’istanza ARM via forwarding SSH: health, creazione progetto, nove campioni, selezione riferimento/DPI, layout da sei slot, export SSE completato e ZIP scaricato, backup/ripristino con nuovo ID, chiamata API generica. Un aggiornamento con revisione superata è stato rifiutato senza cambiare il valore più recente. I due progetti di verifica sono stati archiviati. I test permanenti CLI passano: redirect senza propagare credenziali e download troncato senza corrompere il file precedente; corretta anche la chiusura delle risposte HTTP di errore.

Eseguito backup completo a servizio Studio fermo, copiato fuori dalla VM (536.382 byte), estratto in directory temporanea e verificato con `PRAGMA integrity_check = ok`. Dopo il riavvio le revisioni e il riferimento dei progetti risultavano conservati. I backup sono privati e fuori da Git; non è stata impostata una pianificazione automatica off-host.

La credenziale macchina Cloudflare per la CLI è stata esplicitamente rimandata. Non è stato creato alcun service token o bypass: la CLI è verificata sull’API tramite SSH, non con autenticazione macchina sul dominio pubblico.

## Rientro dal login Cloudflare Access

La segnalazione reale `cross_origin: cross-site requests disabled` ha individuato un errore nel middleware: il blocco cross-site comprendeva anche la navigazione della pagina principale dopo il login esterno. Non era un problema dell’allowlist email. Ora l’eccezione riguarda soltanto GET/HEAD non-API con modalità `navigate` e destinazione `document`; controlli Host/Origin e blocchi di API, mutazioni, fetch e iframe restano attivi.

Passati `go test ./internal/server` e la [CI 48856937066](https://github.com/heph2/lorebound-print-studio/actions/runs/48856937066). In Chromium è stata esercitata una vera navigazione tra origini diverse verso l’app corretta: osservati con CDP `Sec-Fetch-Site: cross-site`, `Sec-Fetch-Mode: navigate`, `Sec-Fetch-Dest: document`, pagina HTTP 200, UI renderizzata e successiva API same-origin HTTP 200, senza errori browser.

Pubblicata e applicata su Gengar l’immagine multiarch `sha256:9dd315c72b85fdf9a3809812e30ae630f9903b173813a1b811c41d776c2c25ae`, sorgente `ec93405`, dopo un nuovo backup completo copiato fuori dalla VM. All’origine di produzione, con Host e Origin del dominio pubblico: navigazione GET/HEAD HTTP 200; API cross-site, POST, iframe e Origin estranea HTTP 403; normale API dopo la navigazione HTTP 200. Il container è healthy, il negozio è rimasto healthy e la richiesta pubblica anonima continua a ricevere HTTP 302 verso Access. Nessuna modifica alle identità autorizzate o policy di bypass.

## Jig Fusion Mini e pretaglio — 12 dicembre 2026

Analizzato in SolidCraft il vero STEP `Jig Omni.step` dell’archivio fornito, importato senza errori. Le facce delle tasche confermano cinque alloggiamenti 63,3×88,3 mm, passo 64,55 mm, fondo a −0,7 mm rispetto al bordo e inserto complessivo 324×107,9×5 mm. Sorgente e 3MF preservati in `hardware/fusion-omni-mini-5/`.

Passati `go test ./internal/engine -run 'TestJig|TestPrecutDXF'`: mappatura copie fra taglio A4 e caricamenti, batch parziali, flip individuale, offset indipendenti dal taglio, rifiuto configurazioni incompatibili, raster dei tre canali, DPI, hash e contorni DXF chiusi/raccordi esatti inclusi raggio zero e massimo. Il nuovo test di export ha anche individuato e corretto un difetto preesistente del formatter SVG degli angoli arrotondati, che produceva `%!f(BADINDEX)`. Nessun test di wording è stato mantenuto.

Build Docker finale riuscita, inclusi Go e controllo/build Astro con zero errori e warning. Esercitata CLI reale: selezione del jig/DPI, layout 5+4, backup e ripristino conservando profilo e geometria. In Chromium gestito verificati selettore normale→jig salvato, due caricamenti, distinta con riferimento A4, quinta tasca vuota, istruzioni export e avvio ZIP con completamento SSE. Nessun errore browser osservato.

ZIP di nove esempi geometrici scaricato: 12 PNG tutti 3827×1274 px a 300 DPI, una griglia A4 di nove contorni in SVG e DXF, nove righe CSV con slot 0–4 poi 0–3, 26 SHA-256 corrispondenti e hash STEP di provenienza corretto. Copiati pretaglio raggio 3 mm, profilo e guida dal vero export nel percorso hardware. Prova ZIP in `~/Downloads/Lorebound-Jig-Mini-5-prova.zip`; screenshot [ultimo caricamento](../hardware/fusion-omni-mini-5/loading-batch-2.webp).

Attivata la build locale su porta 8088 conservando il volume Compose. Il tentativo SSH verso Gengar è scaduto per timeout: questo incremento non è stato applicato al dominio pubblico. Non sono stati aperti firewall né cambiati controlli Access.

Nessuna prova fisica di importazione in Silhouette/xTool Studio, taglio, fit FDM, tenuta delle carte, altezza, adesione/cura, stampa al vivo o registro duplex è stata eseguita. Il supporto nominale da 0,375 mm resta sotto il bordo della tasca: richiede controllo reale, non un’altezza certificata dal CAD.


## Produzione Jig e bridge Bluetooth — 12 dicembre 2026

Il limite di deploy del paragrafo precedente è risolto: CI `48981550255`, sorgente `358beff`, manifest multiarch `sha256:56d15e42cf31107fdffdeef0fb180517c370a4560b9f4d4189b393aeea0ba724`. Attivato su Gengar tramite infra `65e4f80`, dopo backup completo copiato off-host e integrità SQLite `ok`. I tre progetti esistenti sono identici prima/dopo; container/tunnel attivi, negozio invariato, Access ancora obbligatorio. Rimossa la regola SSH temporanea.

Per il bridge: passati 19 test Python di sicurezza e i test Go mirati `TestBridge|TestCut` in engine/server; build Go e Astro/TypeScript riuscita, zero errori/warning frontend. Verificati claim/conferma concorrenti, scope/revoca credenziali, ownership dei job, scadenza, migrazione e recupero dopo riavvio, geometria e approssimazione delle curve, mancato replay dopo ACK perso, errori parziali/timeout, armamento temporaneo e rifiuto di dispositivo/firmware non supportati. Il controllo scope preserva gli header Basic inoltrati da un reverse proxy autenticante.

Costruito il pacchetto Nix x86_64-linux con driver esterno fissato. CLI `doctor` eseguita; `lbstudio-bridge` disponibile localmente. Discovery BLE reale completata senza dispositivi Cameo rilevati. Nessun probe, connessione o taglio fisico eseguito. Corretto un conflitto con la directory della CLI preesistente: configurazione privata dedicata, senza cambiare permessi della directory condivisa.

Contro un container isolato con dati temporanei: pairing dalla UI con token nascosto e file 0600, runner reale in sola lettura, heartbeat e job discovery BLE completato attraverso l’intero protocollo. Piano reale Go di nove sagome validato indipendentemente dal client Python: SHA-256 esatto, curve chiuse, origine A4 7,5/13,5 mm; annullato senza dispatch. Lettura agent del job terminale conserva lo stato completato.

In Chromium gestito verificati stato online/non armato, history, anteprima di nove polilinee, avvio disabilitato senza armamento, annullamento e lingua inglese; nessun errore browser. **Solo per esercitare l’anteprima**, discovery/probe del dispositivo etichettato `SOFTWARE FIXTURE — NON CONNESSA` sono stati forniti via API nel container isolato: non sono evidenza di firmware o hardware reali. Runner fermato e nessun taglio confermato.

La compatibilità fisica Cameo, parametri materiale, origine sul tappetino, precisione, fit del jig e stampa Omni rimangono in HEP-23. L’integrazione software è tracciata in HEP-27.

Pubblicata [CI 49014833966](https://github.com/heph2/lorebound-print-studio/actions/runs/49014833966): suite Go completa, test CLI/bridge, check/build frontend e build native AMD64/ARM64 riusciti. Manifest `sha256:8032b348fbac1be3b0725b5e692c0c0347453846f1e22112c7f9e79cce0147da`, sorgente `cc2ebf6`, distribuito su Gengar tramite infra `36a46dd`. Prima dell’attivazione: backup `pre-bridge-20261212T191445Z.tar.gz`, copia off-host da 22.720.174 byte, SHA-256 `721a730a2b7e7e4a2d0ac58e73540e35cba6bf4229e44c2f7e193c1eeb97c8ce`, integrità SQLite `ok`.

Dopo l’attivazione: tre progetti di produzione invariati, API bridge e jig disponibili all’origine, agent senza token HTTP 401, container healthy e tunnel attivo; negozio/PostgreSQL/Redis con uptime precedente. API pubblica anonima ancora HTTP 302 verso Access, nessuna policy bypass. Rimossa e verificata assente la regola SSH temporanea `79B799`. La sessione Cloudflare autorizzata del client non è stata esercitata sul dominio pubblico: browser relay non raggiungibile; pairing/protocollo sono stati provati contro l’istanza locale reale.

Aggiornata anche l’istanza locale `localhost:8088` alla stessa implementazione, dopo backup privato del volume: quattro progetti locali invariati, API bridge disponibile. Il comando `lbstudio-bridge` punta al pacchetto Nix con GC root in `~/.local/share/lorebound-studio/bridge-package`. Rimossi container, credenziali e journal delle fixture isolate.

## Web Bluetooth diretto — 12 dicembre 2026

Passati `go test ./internal/server -run 'TestBrowser|TestBridge'` e 23 test Node 24 del driver browser. Coperti sessioni/capability hash, proprietà immutabili, avvio atomico concorrente una sola volta, isolamento sessioni, scadenze, migrazione 3 e rollback, riavvio e recupero; lato browser hash/schema/geometria, identità/utensile, frame frammentati, query separate dalle indicazioni CONTROL, timeout/disconnessioni senza replay, riserva durevole e Web Lock che impedisce a una seconda scheda di abbandonare il job ancora attivo della prima.

Il controllo del protocollo ha rilevato una discrepanza nel riferimento MIT CameoCut: i nomi forza/velocità del builder sono invertiti rispetto al riferimento GP-GL e a Graphtec.py. Il browser usa `!` per velocità e `FX` per forza, con regressione dedicata forza 33/velocità 1; offset laterale lama 18 SU e componente secondaria 1 SU, senza lift agli angoli. Nessuna prova fisica è dedotta da queste correzioni.

Build Docker Go/Astro riuscita; TypeScript: zero errori, warning e hint. Il Chrome 154 headless disponibile non espone Web Bluetooth; Chromium desktop isolato con flag sperimentale lo espone su Linux, ma il dominio CDP BluetoothEmulation non è disponibile. Non è stato aperto un selettore verso dispositivi reali.

Verificata l’app reale contro un container isolato e una **periferica BLE software** iniettata solo nel test, etichettata `CAMEO 5 — SOFTWARE ONLY`: sono reali frontend compilato, API Go, hash, IndexedDB, Web Locks e flussi HTTP, non GATT/macOS/hardware. Esercitati:

- Browser senza API: collegamento e preparazione disabilitati, bridge alternativo disponibile.
- Connessione su click con user activation, firmware/stato verificati, anteprima di nove contorni dal progetto jig reale; preparazione senza movimenti e avvio bloccato prima della conferma tappetino.
- Doppio clic: un solo job completato, nove contorni, un solo `SO0`, forza 33 e velocità 1 correttamente codificate; 470 scritture verso la fixture, tutte entro 20 byte. Navigazione, modifiche e cambio modalità disabilitati durante l’invio.
- Disconnessione simulata durante l’avvio meccanico: esito incerto, nessuna riconnessione automatica; refresh riconcilia IndexedDB/server senza selettore, connessione o ulteriori scritture.
- Firmware Cameo 4 rifiutato prima dei movimenti; riconnessione successiva solo su nuovo click.
- Risposta `/start` deliberatamente persa dopo accettazione del server: job incerto e nessun comando di esecuzione inviato, senza ripetere l’avvio.
- Controlli italiani/inglesi; nessun errore JavaScript osservato nel percorso riuscito. Le interruzioni deliberate producono errori di rete attesi (`ERR_ABORTED`/fetch interrotto), registrati come incertezza, non soppressi.

Container e dati/credenziali delle fixture rimossi. **Nessun collegamento fisico o taglio Cameo eseguito; Chrome/macOS reale resta da provare con l’operatore.** Guida aggiornata: [browser Mac](silhouette-browser.md), [bridge alternativo](silhouette-bridge.md). App nativa soltanto annotata in HEP-29, senza scaffold o implementazione.

La [CI 49018625367](https://github.com/heph2/lorebound-print-studio/actions/runs/49018625367) ha completato suite Go completa, test CLI/bridge/browser, check/build frontend e pubblicazione nativa AMD64/ARM64. Distribuito il manifest `sha256:d0937121954e213a2010043032b9c3740b0a4d71357ff078452c8b97df0cba82` (sorgente `3d68cbe`) tramite infra `3c6ff4c`, build e attivazione NixOS su Gengar.

Backup prima della migrazione 3: `pre-webbluetooth-20261212T193756Z.tar.gz`, copia off-host privata da 22.720.926 byte, SHA-256 `afdd64de57fa3bda14d5ecb60b1f592d28af0a08390844406faa6e7800367b12`, integrità SQLite `ok`. Dopo attivazione tre progetti di produzione identici, nuova API disponibile, container healthy, tunnel attivo e negozio/PostgreSQL/Redis con uptime precedente. UI della vera istanza ARM64 verificata tramite forwarding SSH privato: browser diretto predefinito e zero errori JavaScript; nessuna fixture o connessione macchina in produzione. Avvio senza capability HTTP 401, API pubblica anonima ancora HTTP 302 verso Access; attribuzione MIT distribuita e servita. Forwarding fermato, regola SSH temporanea `C02722` rimossa e verificata assente.

Anche `localhost:8088` aggiornato con backup privato preventivo, migrazione 3 e quattro progetti locali invariati. Chrome/macOS fisico e una sessione Cloudflare autorizzata dal MacBook restano prove dell’operatore; non sono stati simulati come successi reali.

## Tema Materia UI — 13 dicembre 2026

Integrato il pacchetto originale `@bruceblay/materia-ui@0.1.3`, con Reactor7, sprite incorporati e SFX originali. Sostituito il tema chiaro/scuro con le sei palette native; preferenze audio/palette persistenti nel browser. Rimosso il vecchio stack decorativo di carte dalla schermata iniziale. README e attribuzioni pubbliche distinguono codice MIT, Reactor7 CC BY-NC-SA e diritti separati degli asset di gioco.

Build Docker completa riuscita, con controllo Astro/TypeScript: zero errori, warning e hint. Il build Vite segnala ancora chunk superiori a 500 kB; il warning non è stato soppresso. Prima verifica locale su `localhost:8088`, dati persistenti conservati; il successivo deploy pubblico è documentato sotto.

Verificato in Chromium gestito contro frontend compilato e API Go reali:

- Reactor7 effettivamente caricato, sprite PNG incorporati nel CSS, nessuna richiesta di risorse a origini esterne.
- Sei palette applicate; palette e mute conservati dopo reload, controlli italiani/inglesi.
- Veri buffer audio decodificati e avviati con `AudioContext` in stato `running`: cursore/conferma, riattivazione audio, salvataggio, completamento export e conflitto di revisione. Navigazione con mute senza nuovi avvii audio. Nessuna prova di ascolto umano o di uscita audio sul MacBook.
- Progetto geometrico dedicato: modifica quantità, editor, fogli, impostazioni, controlli, Macchine e progresso export. Nessuna connessione Bluetooth o comando hardware.
- Vista desktop 1440×1000 e mobile 390×844 senza overflow orizzontale. A 1280×720 la prima prova ha individuato preferenze fuori dalla finestra: aggiunto scroll verticale alla sidebar e verificato accesso al pulsante audio dopo lo scroll.
- Export jig Fusion a 72 DPI completato via SSE: dieci copie in due caricamenti, dodici PNG da 918×306 px, pretaglio SVG/DXF separato; nessun font o suono aggiunto al pacchetto di stampa.

Il progetto creato per la prova è stato archiviato. Nessun errore JavaScript osservato nel browser; nessun test hardware o nuova suite permanente aggiunta per questo cambio di presentazione.

## Materia UI in produzione — 13 dicembre 2026

La [CI 49103475596](https://github.com/heph2/lorebound-print-studio/actions/runs/49103475596) è riuscita: suite Go, CLI/bridge/browser, controllo/build frontend e pubblicazione nativa AMD64/ARM64. Distribuito il manifest `sha256:c6786b302d4a863c017d0f1fc5ec91b0528809ea714d5d28234edd9b9941a787`, sorgente `404fdad95d3f54ce2d4ec71a3c609aa9887a2d19`, tramite infra `098feab`.

Prima dell’aggiornamento: zero export/tagli attivi; backup completo a Studio fermo e immediatamente riavviato, `pre-materia-20261213T112826Z.tar.gz`. Copia off-host privata da **83.269.726 byte**, SHA-256 `b6df2a76837f66af124a0eb33b6813481c0d0bab6fc008df97dbed2aa9842d00`, hash corrispondente al server e `PRAGMA integrity_check = ok` dopo estrazione. La configurazione Nix precedente coincideva con il flake locale; costruite su Gengar soltanto le derivazioni di Compose/unità/attivazione legate a Studio.

Dopo l’attivazione: quattro progetti JSON identici, immagine ARM64 con revisione OCI corretta, container healthy, API `ok`, stack e tunnel attivi. Backend del negozio, PostgreSQL e Redis conservano gli stessi container e gli stessi tempi di avvio, tutti healthy. API pubblica anonima HTTP 302 verso Cloudflare Access; nessuna nuova policy o porta web esposta.

Browser relay non raggiungibile: la UI reale distribuita è stata esercitata in Chromium gestito tramite forwarding SSH privato. Verificati Reactor7 caricato, sprite incorporati, sei palette, cambio colore, mute/riattivazione e veri buffer audio con contesto `running`, apertura di una carta esistente e anteprima Konva. Nessuna risorsa esterna o errore JavaScript osservato; attribuzioni `/licenses/materia-ui.txt` servite correttamente. Nessun progetto creato/modificato e nessun comando hardware durante questa verifica di produzione. Non equivale a una sessione Access autorizzata sul MacBook o a una prova dell’uscita audio fisica.

Forwarding chiuso. Rimossa la regola SSH temporanea `3FDBF4`; verificato il ripristino dell’insieme originale delle regole NSG. Configurazione attiva: `/nix/store/jpwvcf6bcxnvfl8qifky5saa1gls50zj-nixos-system-gengar-26.11.20260928.7a0f122`.

## Cornice sorgente CTS e bleed sul jig — 13 dicembre 2026

Import manifest e modello supportano `source_crop` nei pixel dell’artwork orientato. Il motore mantiene il riferimento comune di colore/maschere e usa i pixel nativi circostanti per il bleed sorgente. Nessun ricampionamento a scala 1: la prova con alpha parziale ha individuato una quantizzazione RGB evitabile, corretta saltando il resize inutile. La risoluzione di preflight confronta i pixel del trim con la griglia di export arrotondata, evitando il falso avviso 1200/1200 DPI per 4157 pixel su 88 mm.

Passati i test mirati di modello/importer, l’intero package engine dopo la correzione a scala 1, `TestSourceCropPreflightAndActualDimensions` dopo il confine di arrotondamento e `TestRevisionPersistenceAndPortableRestore` per crop/modalità conservati dopo riavvio e ripristino. Coperti crop invalidi/orientati, mask proporzionali, legacy senza crop, impronte bleed fuori canvas/sovrapposte/escluse e pretaglio invariato. Build Docker e Astro/TypeScript riusciti con zero errori/warning/hint del check; rimane il warning Vite sui chunk grandi.

Esercitato il percorso reale con quattro carte CTS dell’operatore, senza inserire artwork privati in Git: dieci PNG nativi 3047×4205, colori byte-identici e maschere grigie opache derivate dall’alpha, unione per massimo. Importazione HTTP, modifica via CLI, preflight senza errori, layout Fusion e export completati a 1200 DPI, bleed 500 µm, trim sorgente 24/24/3000/4157. Ripristino del backup verificato con tutte le immagini, crop e impostazioni; copia di prova archiviata.

Controllo indipendente dello ZIP esportato: sei PNG full-canvas 15307×5098 con metadati 1200 DPI, sedici hash corrispondenti, quattro assegnazioni CSV, quinta tasca e tre canali retro vuoti. Le regioni rettilinee delle maschere stampate, compreso lo strabordo, corrispondono pixel per pixel ai fotogrammi sorgente; pretaglio A4 conserva quattro contorni 63×88 mm/raggio 3 mm, senza crocini. In Chromium gestito verificati immagini caricate, crop originale anziché miniatura, batch a quattro e impostazione overspray 0,5 mm; nessun overflow orizzontale o errore JavaScript osservato.

Non eseguite stampa/taglio, calibrazione, misura altezza o prove fisiche del jig. I file restano bozze da calibrare; l’overspray ammesso dal modello non certifica la compatibilità della testina e sporca il jig.

## Bleed sorgente in produzione — 13 dicembre 2026

La [CI 49131616527](https://github.com/heph2/lorebound-print-studio/actions/runs/49131616527) ha completato suite Go, CLI/bridge/browser, controllo/build frontend e pubblicazione nativa AMD64/ARM64. Distribuito il manifest `sha256:f3ffb4565b5158b1bddf6ed896661ac88c1cd217fc3c39182ef611122e2df5c7`, sorgente `8f8c2c3e7983cbf7b6de383c5619ce39247de27d`, tramite infra `043e65f`.

Backup completo a Studio fermo con riavvio garantito: `pre-source-bleed-20261213T160505Z.tar.gz`, copia off-host 0600 da **83.269.715 byte**, SHA-256 `79b8e9d4765256291437f190895c799dfb1534f272880ca21b1be028e3e55e33` uguale al server e integrità SQLite `ok`. Prima dell’attivazione, snapshot progetti ancora identico e zero export/tagli attivi. Dry-activate interessava solo `lorebound-studio-stack`.

Dopo l’attivazione: quattro progetti JSON identici; runtime ARM64 fissato alla revisione esatta; container healthy, stack e tunnel attivi. Medusa, PostgreSQL e Redis conservano ID, tempi di avvio e salute precedenti. Il progetto CTS reale inviato a `POST /api/layout` produce lo stesso batch e pretaglio dell’istanza locale, senza salvare nuovi dati. UI distribuita esercitata tramite forwarding privato: campo overspray modificabile presente, valore esistente zero conservato, avviso e canvas senza overflow; nessun errore JavaScript o modifica progetto. API pubblica anonima HTTP 302 verso Access.

Anche l’istanza locale è aggiornata al codice finale: preflight delle quattro carte con nove avvisi non bloccanti, nessun errore o falso avviso di risoluzione. Export rigenerato; SHA-256 dei sei raster identici alla prima verifica, manifest con preflight corretto. Pacchetti import/progetto/stampa, distinta dei layer, report e istruzioni consegnati nella cartella SMB `Dark Indigo/LBS-Ready-2026-12-13`; hash dei file consegnati verificati. Originali e artwork esclusi non modificati, nessuna immagine privata pubblicata su GitHub; staging e convertitore temporanei rimossi.

Browser e forwarding chiusi. Regola SSH temporanea `AF6739` rimossa e insieme originale di 30 regole NSG ripristinato. Sistema attivo `/nix/store/md5dg8hj1ajwq61ppz7lhd2qw74kmw1k-nixos-system-gengar-26.11.20260928.7a0f122`. Nessuna prova fisica o sessione Access autorizzata sul MacBook è dedotta dalle verifiche locali/private.

## Maschere White Only / Varnish Only trasparenti — 13 dicembre 2026

L’operatore ha segnalato che lo sfondo nero opaco dei PNG di copertura sarebbe stampato in White Only/Varnish Only. L’export non richiede più di sopprimere quello sfondo tramite Print by grayscale: le maschere sono bianche su trasparente, con la copertura finale nell’alpha. Conversione solo in codifica PNG tramite vista `image.Alpha` sul buffer di copertura: nessun secondo canvas RGBA e nessuna modifica a calcolo delle maschere, colore, posizione, DPI o taglio.

Passati `TestCustomAndHighDPIBundle`, `TestDraftBundle` e `TestJigSourceBleedBundlePreservesCropAndPrecut`: alpha zero fuori dalla maschera/nei retro vuoti, RGB bianco per tutti i pixel visibili e copertura parziale preservata a 450/900/1200 DPI. Build Docker e Astro/TypeScript riusciti, zero errori/warning/hint del check; rimane il warning Vite sui chunk grandi. Rimosso un vecchio controllo di wording del README dal test multirisoluzione.

Rigenerati realmente import, progetto e stampa Dark Indigo con sei maschere sorgente bianche su alpha, senza modificare alcun valore di copertura originale. Audit indipendente del bundle a 1200 DPI: quattro canali maschera RGBA full-canvas 15307×5098, nessun pixel visibile non bianco, sfondo/quinta tasca/retro con alpha zero, copertura e allineamento nativi preservati. SHA-256 di colore, pretaglio SVG/DXF e distinta invariati; tutti gli hash del manifest corrispondenti. Nessuna prova fisica Omni eseguita.

### Distribuzione e prova reale ARM64

La [CI 49135479025](https://github.com/heph2/lorebound-print-studio/actions/runs/49135479025) ha completato suite Go, CLI/bridge/browser, controllo/build frontend e pubblicazione nativa AMD64/ARM64. Distribuito `sha256:af24899d31c64f86c3030f888906c878e8ef0b1bc98e28aa3635888e47d3cdbe`, sorgente `f6e48ee7be859498170d2a4a68bbfeb157371bed`, tramite infra `082b3b7`. Costruzione/dry-activate hanno interessato solo la configurazione dello Studio.

Backup a Studio fermo con riavvio garantito: `pre-transparent-masks-20261213T164056Z.tar.gz`, copia off-host privata 0600 da **245.324.017 byte**, SHA-256 `0ed74eb043749d475b55c30e1723709a802ce5ecdfcae9f4ad430b6c1f70f9f9` corrispondente al server, integrità SQLite `ok`. Nessun export/taglio attivo prima dell’attivazione; cinque progetti JSON identici prima/dopo e dopo la prova di export. Medusa/PostgreSQL/Redis mantengono ID, tempi di avvio e salute precedenti. Container Studio healthy, stack e tunnel attivi.

Contro l’istanza ARM64 reale, la CLI ha generato il job `212b7782-f1cc-4620-8c8f-f6a2713cc715` sul progetto Dark Indigo esistente, revisione 5, a 1200 DPI. Completato e scaricato: i quattro PNG White/Varnish fronte/retro sono byte-identici alle maschere trasparenti verificate indipendentemente. Il progetto conserva le sei sorgenti di copertura opache preesistenti: provato che non occorre reimportare o cambiare i dati per ottenere il nuovo export. Il download temporaneo di verifica è stato rimosso; il job completato rimane disponibile nello Studio.

UI locale e distribuita verificate in Chromium gestito, con istruzioni White Only → Color Only → Varnish Only e conservazione dell’alpha; nessun errore JavaScript osservato. UI locale a 1440×1000 senza overflow orizzontale. In produzione usato forwarding privato, non una sessione Access autorizzata del MacBook. API pubblica anonima ancora HTTP 302 verso Access.

Aggiornati su SMB tutti e tre gli ZIP Dark Indigo, report, distinta, istruzioni e SHA256SUMS; le due maschere finali sono disponibili anche sfuse in `Maschere-Omni-trasparenti/`. Copie consegnate verificate per hash; originali CTS invariati. Browser e forwarding chiusi, regola SSH temporanea `42154A` rimossa e insieme originale di 30 regole NSG ripristinato. Sistema attivo `/nix/store/x1rxmhvjdmqg6z1acqv1gynzm227cvbg-nixos-system-gengar-26.11.20260928.7a0f122`. Nessuna stampa o taglio fisico eseguito.
