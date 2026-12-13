# Lorebound Print Studio

Preparazione locale di fogli di carte personalizzate: importazione, retro predefinito e override, maschere bianco/vernice, bleed, impaginazione duplex ed export allineati. Go + SQLite + libvips, interfaccia Astro/React/Konva. Nessun servizio cloud o CDN richiesto durante l’uso.

**Workflow fisico Cameo 5 / Omni O1 non ancora verificato.** Sono disponibili il profilo dei crocini estratti dal PDF reale di Silhouette Studio e il workflow senza crocini con jig Fusion. La Cameo 5 può ricevere tagli direttamente da Chrome via Bluetooth LE, oppure dal bridge locale opzionale, solo con piano e conferma espliciti. Omni rimane manuale; i file non sono job certificati.

## Avvio

Requisiti: Docker Engine e Docker Compose v2; `make` per gli alias.

```sh
git clone https://github.com/heph2/lorebound-print-studio.git
cd lorebound-print-studio
docker compose up --build
```

Apri **http://localhost:8080**. Il primo build scarica dipendenze; successivamente il container funziona offline. SQLite, originali e ZIP esportati risiedono nel volume `studio-data`. `docker compose down` conserva il volume; **non usare `down -v` se vuoi conservare i dati**.

```sh
make dev       # stesso avvio, in primo piano; ricompila le modifiche, non un watcher
make test      # test comportamentali Go + controllo Astro/TypeScript, via Docker
make build     # immagine distribuibile completa
make stop      # ferma senza cancellare i dati
```

Per cambiare porta: `PORT=8081 docker compose up --build`. Per l’hosting leggi [deploy e backup](docs/deployment.md); frontend statico da solo non basta: serve il backend con disco persistente.

### Servizio online

**https://studio.lorebound.shop** è ospitato su Gengar (OCI ARM64). Cloudflare Access richiede un codice inviato a uno degli indirizzi autorizzati. **Tutti gli utenti autorizzati condividono progetti e libreria**: non ci sono spazi personali o ruoli applicativi.

Il backend è raggiungibile soltanto su loopback; Cloudflare Tunnel controlla firma e audience del token Access prima di inoltrare le richieste. Configurazione NixOS, immagine fissata per digest e volume persistente sono gestiti nel repository `infra`, sotto `hosts/gengar/studio.nix`. Il negozio/API Lorebound esistente resta separato. I progetti della workstation non vengono trasferiti automaticamente: usa backup e ripristino.

Release attuale dello Studio: **maschere bianco/vernice trasparenti per White Only e Varnish Only**, pubblicata il 13 dicembre 2026 dal codice `f6e48ee`, dopo [CI AMD64/ARM64 riuscita](https://github.com/heph2/lorebound-print-studio/actions/runs/49135479025), backup off-host e verifica di un export reale sul server. Bleed sorgente, jig e tema Materia UI rimangono disponibili. [Digest e dettagli del deploy](docs/deployment.md).

### CLI locale

È disponibile **`cli/lbstudio.py`**, Python 3.10+ senza dipendenze esterne; sulla workstation è installato anche il comando **`lbstudio`**.

```sh
lbstudio --help
lbstudio --url http://localhost:8088 health
lbstudio --url http://localhost:8088 projects list
```

La CLI gestisce progetti, artwork/import ZIP, DPI e riferimento crocini, layout/preflight, export con avanzamento SSE, download, backup e ripristino. Il comando `api` copre anche gli altri endpoint. [Comandi e autenticazione](docs/cli.md).

Per operare sul server senza una credenziale macchina, usa un forwarding SSH autorizzato:

```sh
ssh -N -L 18081:127.0.0.1:8081 gengar
lbstudio --url http://127.0.0.1:18081 projects list
```

Il forwarding richiede che OCI consenta SSH dal tuo IP. L’apertura temporanea usata per il deploy viene rimossa; non è un accesso pubblico al backend. La credenziale Cloudflare dedicata alla CLI è stata rimandata: il dominio pubblico resta protetto, senza bypass.

## Flusso

1. Crea un progetto; carica i tuoi PNG/JPEG/WebP/TIFF oppure l’esempio geometrico originale incluso nell’app.
2. Importa immagini multiple o ZIP. Rivedi nomi, assegnazioni e avvisi sui duplicati. Gli originali rimangono invariati, identificati da SHA-256.
3. Imposta quantità, retro predefinito/override, fit/fill, bleed e maschere indipendenti. Nessuna sotto-base bianca viene aggiunta automaticamente alle illustrazioni; il profilo di registrazione aggiunge invece le proprie patch bianche.
4. Controlla fogli, esclusioni, duplex e preflight. La geometria resta in micrometri interi; la dimensione di taglio non viene ridotta per far entrare più carte.
5. In **Impostazioni → Identità e formato → Risoluzione (DPI)** scegli un valore intero da **72 a 1200**; conferma con **Invio** oppure esci dal campo. Poi apri **Esporta → Genera bozza ZIP**. Ogni foglio contiene sei PNG full-page allineati, SVG di taglio senza crocini, proof PDF a dimensione fisica, anteprima e target di misura. Il manifest include snapshot immutabile, hash, geometria e avvisi.

Il proof PDF è ridotto in risoluzione e non sostituisce i PNG finali. Le simulazioni foil non sono prove colore. Stampare sempre al 100%, senza adattare alla pagina.

### Crocini dal PDF di Silhouette Studio

1. Apri **Impostazioni → Profilo e area utile → Registrazione** e seleziona **Silhouette · A4 · riferimento PDF**. I progetti esistenti restano senza crocini finché non lo scegli.
2. Il riferimento `cameo-a5-marks.pdf` è in realtà A4: **210,016 × 297,011 mm**, dopo arrotondamento al micrometro. Le dimensioni si bloccano per evitare di deformare il riferimento. Puoi aprire o scaricare il PDF originale dal pannello.
3. In **Fogli → Fronte** vedi i tre crocini originali. Sono ritagli raster del PDF, non ricostruzioni vettoriali: i DPI di esportazione ricampionano una sorgente di circa 600 DPI, senza crearne nuovi dettagli. Le posizioni rimangono fisse anche se cambi gli offset delle carte.
4. Genera un nuovo ZIP: `front-color.png` contiene le patch originali; `front-white.png` copre di bianco opaco l’intera patch, anche con maschere delle carte vuote; `front-varnish.png` lascia quelle zone a zero. Il retro non riceve crocini. `registration/` conserva PDF, ritagli e metadati di estrazione; il manifest registra il riferimento e gli hash.
5. Stampa i PNG finali al 100%, mantenendo la dimensione fisica del manifest e un unico riferimento XY per tutti i canali. Il proof PDF è ridotto, non un file finale per il sensore. Riutilizza il documento Studio che ha prodotto il riferimento; controlla scala e origine di `cut.svg`, che contiene soltanto percorsi di taglio.

Il layout riserva automaticamente le tre patch, includendo il bleed delle carte: con la griglia predefinita, carte 63×88 mm e bleed 1 mm rimangono **6 slot**, senza ridimensionare le carte. Questo **non certifica l’area stampabile/tagliabile di Studio**: le zone tratteggiate non sono presenti nel PDF. Servono ancora screenshot delle zone e del pannello crocini, più prove reali di lettura e taglio. Le esclusioni aggiuntive si impostano separatamente. Per togliere i crocini scegli **Nessuna · senza crocini**; il formato torna modificabile.

### Cambiare risoluzione e controllare il risultato

Il valore predefinito resta **600 DPI**. Puoi usare anche valori personalizzati, per esempio **450** o **900**, e salire fino a **1200 DPI**. La risoluzione è salvata nel progetto, inclusa nel backup e fotografata nello snapshot di ogni nuovo export: i pacchetti già generati non cambiano.

| DPI | Canvas A4 nominale 210×297 mm in pixel |
| --- | --- |
| 300 | 2480 × 3508 |
| 600 | 4961 × 7016 |
| 900 | 7441 × 10524 |
| 1200 | 9921 × 14031 |

Il riferimento PDF misura invece 210,016×297,011 mm: a 300 DPI produce **2481×3508 px**. Usa le dimensioni mostrate nell’app e nel manifest, senza forzare quelle del formato nominale.

Cambiano i pixel, **non** le dimensioni delle carte, i millimetri del foglio o le coordinate SVG. Il pannello Impostazioni mostra le dimensioni pixel del canvas; Controlli segnala sorgenti con risoluzione insufficiente. Aumentare i DPI non ricrea dettagli mancanti nell’artwork e richiede più tempo, memoria e spazio.

Il limite è **150 megapixel per canvas**: A4 a 1200 DPI rientra, ma formati personalizzati più grandi possono essere rifiutati. Nessun ridimensionamento o abbassamento automatico dei DPI. Per lavorare a 1200 DPI usa la configurazione Docker fornita, con limite RAM 2 GiB e heap Go gestito tramite `GOMEMLIMIT=1GiB`.


## Stampare più layer della stessa carta

I layer non sono carte da sovrapporre né il numero di passate della stampante. Sono **canali di inchiostro sulla stessa superficie**, con la stessa geometria.

| File per il fronte | Funzione |
| --- | --- |
| `front-white.png` | Dove depositare il bianco di sotto-base |
| `front-color.png` | Illustrazione a colori |
| `front-varnish.png` | Dove depositare la vernice di finitura |

Per il retro valgono gli equivalenti `back-*.png`. `Quantità` nell’app aumenta le copie della carta sul foglio, non gli strati di inchiostro.

**Formato delle maschere esportate:** PNG **bianchi su trasparente**, senza rettangolo nero opaco. La copertura è nell’alpha: 0 = nessun inchiostro, 255 = massimo, valori intermedi = copertura parziale. Anche lo sfondo, le tasche inutilizzate e i retro mancanti sono trasparenti. Il canvas completo e i DPI rimangono identici al colore.

Gli export precedenti con sfondo nero opaco **non vengono convertiti retroattivamente**: rigenera lo ZIP dal progetto esistente e sostituisci i file già importati in xTool, conservando dimensioni/XY. Non occorre reimportare le carte in LBS: anche le vecchie sorgenti di copertura vengono esportate nel nuovo formato trasparente.

### Preparare le maschere nell’app

In **Carte**, scegli Fronte o Retro e imposta separatamente Bianco e Vernice:

- **Vuota**: nessun inchiostro di quel canale. Utile per lasciare scoperto il foil o non applicare vernice.
- **Piena**: copertura massima dell’intera sagoma con bleed. Un bianco pieno non è adatto se vuoi conservare il riflesso del foil in quelle zone.
- **Dall’alfa dell’illustrazione**: copre le parti non trasparenti dell’artwork. **Non riconosce automaticamente le zone da rendere opache**: un PNG rettangolare completamente opaco produce bianco su tutto il rettangolo.
- **Maschera importata**: usa un’immagine di copertura selettiva; nero = niente, bianco = massimo, grigi = valori intermedi. Per esempio bianco sui testi da rendere opachi, nero sulle zone dove vuoi mantenere il foil. La vernice ha una maschera indipendente.

### Passaggio in xTool Studio

La [documentazione ufficiale di xTool Studio Desktop 1.11](https://support.xtool.com/article/4157) descrive la copertura di bianco/vernice in base all’opacità e la modalità **Print by grayscale**. Gli export LBS usano direttamente **bianco + alpha**, non uno sfondo nero da sopprimere tramite grayscale. Conserva la trasparenza in importazione; la versione installata e il risultato fisico restano da verificare.

Per un **provino di carta foil osservata dal lato stampato**:

1. Importa i canali dello stesso lato nello stesso riferimento XY e alla dimensione fisica del foglio indicata nel manifest, per esempio 210×297 mm. Non ritagliare bordi, non applicare auto-fit/Smart Mask separatamente e non riallineare ogni file a occhio.
2. Usa `front-white.png` in **White Only**, conservando l’alpha. Non appiattire la maschera su uno sfondo e non stamparla come normale immagine RGB. In Studio 1.11 **Print by grayscale** è compatibile con i pixel bianchi, ma non serve a nascondere un rettangolo nero.
3. Usa il file colore per l’illustrazione. Non aggiungere inconsapevolmente una sotto-base automatica **White+Color** se hai già predisposto un bianco selettivo: potrebbe coprire anche le aree foil che intendevi lasciare scoperte.
4. Usa `front-varnish.png` in **Varnish Only**, conservando la trasparenza, se desiderata.
5. Se procedi con job separati, mantieni il foglio fissato e gli stessi riferimenti tra bianco → colore → vernice. Se usi una modalità combinata, verifica l’ordine e l’uso della maschera personalizzata nella versione reale del software: l’app non invia automaticamente un job multicanale a Omni.

**Numero di passate e densità di inchiostro si impostano in xTool Studio.** Non sono la copertura della maschera e non si controllano duplicando le carte. Più bianco o vernice cambia opacità, spessore e finitura: fai un provino prima di produrre. Una stampa vista attraverso un supporto trasparente può richiedere un ordine diverso.

I file `calibration-*.svg` sono target di misura, **non crocini Cameo 5**. I crocini del PDF reale sono disponibili scegliendo il riferimento in Registrazione; non sostituirli con i target generici.

### Tagliare prima, stampare sul jig Mini

È disponibile il workflow **Pre-taglio → Fusion · Omni Mini · 5 carte**, ricavato dallo STEP del jig fornito. In **Impostazioni → Flusso di lavoro** selezionalo dopo l’importazione delle immagini.

- **Cameo:** supporti vuoti 63×88 mm in griglia A4 3×3, senza crocini. Export **DXF per Studio Basic** e **SVG per Designer o superiore**: sono gli stessi tagli, importare un solo formato.
- **Omni Mini:** cinque tasche reali per caricamento, canvas fisso **324×107,9 mm**. Nove carte producono due caricamenti **5+4**, con PNG full-canvas allineati bianco, colore e vernice per fronte/retro.
- **Distinta:** `loading.csv` associa ogni carta/copia al foglio di pretaglio e alla tasca; `jig/placement-guide.svg` mostra orientamento e battute, ma non è un file da stampare o tagliare.
- **Registro:** accostare le carte a sinistra e in basso, lato incavi circolari in alto. Per il retro girare ogni carta individualmente e rimetterla nella stessa tasca, non ribaltare il vassoio.

Il jig Fusion ha un fondo e **non è la guida rimovibile A4** descritta sotto. Le tasche sono profonde 0,7 mm: con stock da 0,375 mm le carte rimangono nominalmente 0,325 mm sotto il bordo. Altezza, tenuta e posizione rispetto alla macchina richiedono un provino. L’abbondanza parte da zero; puoi aumentarla in Impostazioni per spruzzare intenzionalmente oltre la carta. LBS rifiuta impronte fuori canvas, sovrapposte o nelle esclusioni; non protegge il jig dall’inchiostro e non certifica altezza, pulizia o stampa al vivo.

In xTool Studio conserva canvas, XY e trasparenza comuni e configura manualmente **White Only → Color Only → Varnish Only**. [Istruzioni complete e sorgenti originali del jig](hardware/fusion-omni-mini-5/README.md).

### Controllo Cameo da LBS

La modalità predefinita **Browser** nella scheda **Macchine** usa Web Bluetooth: apri LBS in **Chrome sul MacBook**, scegli esplicitamente la Cameo, verifica il firmware, prepara l’anteprima del foglio A4 e conferma il caricamento prima di avviare il taglio. Nessun Terminale, programma locale o token da copiare. Safari e Firefox non supportano questa modalità.

La scheda deve restare aperta e visibile e il Mac sveglio. Piani monouso e registro locale impediscono il reinvio automatico dopo refresh/errori; per fermare movimenti già accodati servono i pulsanti fisici della macchina. [Guida browser Mac/Chrome e prove sorvegliate](docs/silhouette-browser.md).

La modalità **Bridge locale** resta un’alternativa esplicita: richiede un client su un computer vicino alla Cameo e armamento temporaneo dalla CLI, senza porte locali esposte.

```sh
nix build .#bridge
./result/bin/lbstudio-bridge doctor
./result/bin/lbstudio-bridge scan --transport ble
```

Il runner alternativo parte in sola lettura. Installazione, associazione Cloudflare Access e armamento sono descritti in [Bridge locale Silhouette](docs/silhouette-bridge.md). Nessuna modalità certifica il materiale o la precisione della propria Cameo; non avviare tagli non sorvegliati.

### Dima A4 stampabile in 3D

In [`hardware/a4-loading-jig/`](hardware/a4-loading-jig/) trovi progetto parametrico SolidCraft, STEP, STL e istruzioni di stampa/assemblaggio per una **guida rimovibile** sul tappetino adesivo del piatto standard O1. Tutti i pezzi entrano nella A1 Mini; stampare due angoli A, due B e quattro piastrine.

Il foglio fisico è A4 nominale 210×297 mm; la cornice non sostituisce la calibrazione XY. **Rimuoverla prima di scansione, misura altezza e stampa**, lasciando il foglio fissato per i tre canali. Geometria e mesh verificate digitalmente; fit e precisione fisica non ancora misurati.

## ZIP di importazione

```text
card01.front.png
card01.back.png
card01.front.white.png
card01.front.varnish.png
card01.back.white.png
card01.back.varnish.png
```

Le immagini senza suffisso sono fronti. Ordinamento naturale (`card2` prima di `card10`). In presenza di ambiguità l’import viene rifiutato, non interpretato silenziosamente: correggi i nomi o usa un manifest esplicito.

```json
{
  "cards": [{
    "name": "Carta 01",
    "quantity": 2,
    "front": {"artwork": "art/front.png", "white": "masks/white.png"},
    "back": {"artwork": "art/back.png"}
  }]
}
```

Salvalo come `manifest.json` nel ZIP; percorsi relativi alla radice dell’archivio, case-sensitive. `id` opzionale deve essere un UUID. Il retro può omettere `artwork` per ereditare quello del progetto. Le maschere importate hanno copertura **nero = 0, bianco = 255**, moltiplicata per l’alpha; nessuna polarità è dedotta dal nome.

### Sorgenti con bleed già incluso, per esempio Card Texture Studio

Non ritagliare separatamente colore e maschere. Conserva lo stesso fotogramma e indica il rettangolo di **trim** nei pixel dell’artwork originale già orientato:

```json
{
  "cards": [{
    "name": "Carta CTS",
    "front": {
      "artwork": "card.front.png",
      "white": "card.front.white.png",
      "varnish": "card.front.varnish.png",
      "source_crop": {"x": 24, "y": 24, "width": 3000, "height": 4157}
    }
  }]
}
```

Il valore dell’esempio è valido per gli export CTS **3047×4205 px** con trim dichiarato **63,5×88 mm** e bleed **0,5 mm**; non è un preset universale. Il manifest seleziona **Generazione abbondanza → Dalla cornice originale**. Il trim viene centrato e adattato senza deformazioni alla carta fisica; i pixel circostanti riempiono l’abbondanza del progetto, senza inventare estensioni oltre la sorgente. Sul jig da 63×88 mm resta il taglio fisico 63×88, non 63,5×88. Le maschere seguono esattamente lo stesso riferimento, anche se hanno risoluzione proporzionale diversa.

In **Carte → Rettangolo di taglio nella sorgente** puoi correggere X/Y/larghezza/altezza; in **Impostazioni** regoli l’abbondanza fisica e i DPI. Un import aggiunge immagini/carte, **non** cambia automaticamente profilo, DPI o abbondanza del progetto. Per ripristinare insieme immagini e impostazioni usa invece **Ripristina backup** con un backup LBS. Per separazioni CTS trasparenti, conserva la copertura alpha e sostituisci l’RGB con bianco: zone escluse trasparenti, senza sfondo opaco. Non importare come copertura il solo RGB di un layer nero trasparente.

Limiti: 128 MiB per richiesta, 256 MiB espansi/1000 voci ZIP, 32 MiB/50 MP per raster sorgente, 1000 copie per progetto, 150 MP per canvas, DPI interi 72–1200. Anche una singola sorgente ricampionata resta limitata a 50 MP: proporzioni estreme o carte molto grandi possono essere rifiutate. SVG/PDF come artwork, archivi annidati, symlink, traversal e formati sconosciuti sono rifiutati. Le maschere devono avere proporzioni coerenti con l’artwork.

## Identità Lorebound

Wordmark e simbolo ufficiali sono distribuiti localmente in `frontend/public/branding/`, copiati senza modifiche dagli asset correnti dello storefront Lorebound (`apps/etsy-storefront/public/assets/`). Il wordmark nero viene visualizzato in bianco sull’interfaccia scura; il simbolo conserva i colori originali. Le carte geometriche restano esempi, non artwork del catalogo ufficiale.

### Tema Materia UI

L’interfaccia usa [`@bruceblay/materia-ui` 0.1.3](https://github.com/bruceblay/materia-ui), con font **Reactor7**, sprite originali della mano/Materia e suoni originali dei menu. Tutte le risorse sono incluse nel build e funzionano senza CDN. Il tema riguarda solo l’interfaccia: artwork, anteprime Konva, misure e file di stampa non ricevono filtri o decorazioni.

Nella barra laterale, **Colore finestre** seleziona una delle sei palette; **Suoni: attivi/disattivati** abilita o silenzia gli effetti. Palette e audio sono preferenze locali del browser. I suoni partono dopo la prima interazione consentita dal browser; navigazione, conferme, salvataggi, errori e completamento dell’export usano gli effetti del pacchetto. Il vecchio selettore chiaro/scuro è sostituito dalle palette Materia.

**Asset originali mantenuti provvisoriamente su richiesta.** La licenza MIT copre il codice della libreria, non garantisce diritti sugli asset estratti dai giochi. Reactor7 è di Caveras ed è distribuito con **CC BY-NC-SA 3.0**, che esclude l’uso commerciale. Sprite e registrazioni Final Fantasy richiedono una valutazione separata dei diritti prima di un impiego commerciale. [Attribuzioni e licenze distribuite](frontend/public/licenses/materia-ui.txt), disponibili anche dall’app in `/licenses/materia-ui.txt`.


## Stato e tracciamento

Questo incremento implementa il flusso import-to-export richiesto dall’handoff e il profilo di registrazione dal PDF reale, non l’intera roadmap. Restano editor pennello/poligoni/feather/morfologia e crop avanzato, layout manuale con slot bloccati, esclusioni poligonali e verifica fisica dei profili hardware.

- [HEP-22 — flusso locale](https://linear.app/heph2/issue/HEP-22)
- [HEP-23 — verifica fisica](https://linear.app/heph2/issue/HEP-23)
- [HEP-24 — editor avanzato/calibrazione](https://linear.app/heph2/issue/HEP-24)
- [HEP-25 — build/deploy](https://linear.app/heph2/issue/HEP-25)
- [HEP-27 — bridge locale Cameo Bluetooth](https://linear.app/heph2/issue/HEP-27)
- [HEP-28 — Cameo dal browser sul MacBook](https://linear.app/heph2/issue/HEP-28)
- [HEP-29 — valutazione futura app nativa](https://linear.app/heph2/issue/HEP-29)

[Spec originale](lorebound-handoff/SPEC.md) · [Hardware e calibrazione](docs/hardware.md) · [API e architettura](docs/contracts.md) · [Verifiche eseguite](docs/verification.md)

La licenza complessiva non è ancora stata scelta; rendere pubblico il repository non concede automaticamente una licenza di riuso. I riferimenti di protocollo CameoCut per il percorso browser sono MIT: [attribuzione distribuita](frontend/public/licenses/cameo-cut.txt). Il driver esterno del bridge Python conserva la propria GPLv2 e non è incluso nel bundle browser.
