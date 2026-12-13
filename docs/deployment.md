# Build, distribuzione e backup

## Confini

Applicazione con accesso completo ai progetti da chi può raggiungerla. Non include account, multi-tenancy o autenticazione applicativa degli utenti; i token del bridge sono credenziali ristrette ai soli endpoint agent e non proteggono l’interfaccia. Non esporre direttamente la porta 8080 a Internet. Per hosting remoto usare HTTPS e autenticazione sul reverse proxy, oppure una VPN privata. SQLite richiede un volume locale persistente, una sola istanza; non usare un filesystem di rete o più repliche.

Non è una SPA distribuibile su GitHub Pages/Vercel statico: il backend Go rende gli export e conserva dati e originali. Una VM Docker o un servizio container con volume persistente è sufficiente; nessuna dipendenza cloud obbligatoria.

Il controllo Cameo dal browser usa il Bluetooth del **MacBook dell’operatore**, non quello della VM: non installare BlueZ su Gengar, non esporre porte macchina e non aggiungere bypass Access. Servire il sito in HTTPS; Web Bluetooth è consentito soltanto in contesti sicuri e con permesso esplicito dell’utente. Non disabilitare `bluetooth` con una Permissions Policy del proxy. Il registro antiripetizione IndexedDB risiede nel profilo Chrome locale, non nel volume server; le capability delle sessioni rimangono in memoria e un riavvio del backend le invalida. [Requisiti e procedura Mac/Chrome](silhouette-browser.md).

## Build dal codice

```sh
docker compose build
docker compose up -d
```

L’immagine contiene Go, frontend statico e libvips runtime. Esegue come UID/GID `10001:10001`, con root filesystem read-only, directory temporanea in tmpfs, capacità Linux rimosse e limite memoria 2 GiB. La porta è pubblicata solo su loopback. `docker compose ps` espone l’healthcheck; `/api/health` risponde senza richieste esterne.

Il volume Compose `studio-data` contiene `studio.db`, WAL, `assets/` ed `exports/`. Con il nome directory predefinito Docker lo chiama `lorebound-print-studio_studio-data`. Se cambi nome progetto Compose, cambia anche il nome del volume. I bind mount personalizzati devono essere scrivibili da UID 10001.

## Deploy attivo: studio.lorebound.shop

Dal 11 dicembre 2026 il servizio è disponibile su **https://studio.lorebound.shop**, su Gengar (OCI, NixOS ARM64, 2 CPU / 12 GB RAM).

- Cloudflare Access usa One-time PIN e una allowlist di indirizzi, con sessione di 24 ore. Gli utenti autorizzati condividono tutto lo Studio; non c’è multi-tenancy.
- Il DNS proxied è un CNAME verso un tunnel dedicato. Il connettore `cloudflared` verifica il JWT Access con team e audience dell’applicazione prima di inoltrare richieste a `127.0.0.1:8081`. Nessuna nuova porta pubblica; il Caddy/API del negozio non è stato modificato.
- `infra/hosts/gengar/studio.nix` gestisce `lorebound-studio-stack` e `lorebound-studio-tunnel`. Le credenziali del tunnel sono cifrate con agenix e caricate con `LoadCredential`, non inserite in chiaro nel Nix store.
- `infra/hosts/gengar/studio-compose.yaml` fissa l’immagine multiarch verificata `ghcr.io/heph2/lorebound-print-studio@sha256:af24899d31c64f86c3030f888906c878e8ef0b1bc98e28aa3635888e47d3cdbe`, sorgente `f6e48ee`, con maschere bianco/vernice trasparenti, trim/bleed sorgente, overspray controllato sul jig, tema Materia UI, workflow Jig Fusion, Web Bluetooth diretto e bridge locale alternativo. Volume **`lorebound-print-studio-data`**, limite 2 GiB, massimo 2 CPU condivise con gli altri servizi.
- Il record DNS è dichiarato in `infra/terraform/cloudflare/studio.tf` e importato nello stato OpenTofu esistente. App Access, allowlist e metodo email si gestiscono nella dashboard Zero Trust, applicazione **Lorebound Print Studio**.

Operazioni sul server, con SSH autorizzato:

```sh
ssh gengar 'systemctl status lorebound-studio-stack lorebound-studio-tunnel'
ssh gengar 'journalctl -u lorebound-studio-stack -u lorebound-studio-tunnel -n 50'
ssh gengar 'curl -fsS http://127.0.0.1:8081/api/health'
```

Aggiornamento: verifica la CI, cambia il digest in `studio-compose.yaml`, esegui il backup e applica il flake Gengar seguendo il workflow di `infra`. Non usare il restart del vecchio `lorebound-stack`: quello gestisce il negozio, non Studio.

Primo backup completo eseguito a servizio Studio fermo, con copia fuori dalla VM in `~/.local/share/lorebound-studio/backups/` sulla workstation; verificata l’integrità SQLite dopo estrazione. Copia server in `/var/backups/lorebound-studio/`, permessi 0600. **Non è stata configurata una pianificazione automatica off-host**: ripeti il backup prima di aggiornamenti e dopo lavoro importante. Per un backup completo usa il volume con il nome esplicito sopra, non il volume del Compose locale.

Aggiornamento Jig Fusion del 12 dicembre 2026: [CI 48981550255](https://github.com/heph2/lorebound-print-studio/actions/runs/48981550255) riuscita; build ARM64 e attivazione NixOS eseguite su Gengar. Backup completo prima del deploy, copia off-host e `PRAGMA integrity_check = ok`; tre progetti esistenti invariati dopo l’attivazione. Profilo `fusion-omni-mini-5-v1` disponibile all’origine, container e tunnel attivi, negozio invariato. La regola SSH temporanea limitata all’IP corrente è stata rimossa; Access continua a proteggere il dominio.

Aggiornamento bridge dello stesso giorno: [CI 49014833966](https://github.com/heph2/lorebound-print-studio/actions/runs/49014833966) riuscita su AMD64/ARM64, applicata tramite infra `36a46dd`. Nuovo backup completo prima della migrazione 2, copia off-host e integrità SQLite `ok`; tre progetti invariati, container healthy, tunnel attivo e negozio con uptime precedente. Agent senza token HTTP 401, API pubblica anonima HTTP 302 verso Access; regola SSH temporanea rimossa. Il bridge usa connessioni HTTPS in uscita e la sessione Access autorizzata dell’operatore: nessuna nuova porta o policy bypass. Vedi [installazione e sicurezza](silhouette-bridge.md).

Aggiornamento Web Bluetooth: [CI 49018625367](https://github.com/heph2/lorebound-print-studio/actions/runs/49018625367) riuscita; infra `3c6ff4c` costruita e attivata su Gengar. Backup completo verificato off-host prima della migrazione 3; tre progetti di produzione invariati, container healthy, tunnel e negozio invariati. UI ARM64 esercitata in Chromium tramite forwarding SSH privato, modalità browser predefinita e nessun errore JavaScript; API di avvio senza capability HTTP 401 e API pubblica anonima HTTP 302 verso Access. Forwarding chiuso e regola SSH temporanea rimossa. Nessuna prova fisica su Chrome/macOS o Cameo è dedotta dal deploy.

Aggiornamento Materia UI del 13 dicembre 2026: [CI 49103475596](https://github.com/heph2/lorebound-print-studio/actions/runs/49103475596) riuscita; immagine ARM64 scaricata e revisione verificata, infra `098feab` costruita e attivata su Gengar. Backup completo `pre-materia-20261213T112826Z.tar.gz`, copiato off-host e verificato con integrità SQLite `ok`. Nessun export/taglio attivo prima dell’aggiornamento; quattro progetti identici dopo il deploy. UI, Reactor7, sprite, palette e audio verificati nell’app reale ARM64 tramite forwarding privato; nessuna modifica ai dati dall’interfaccia durante la prova. Container healthy, tunnel attivo, negozio/PostgreSQL/Redis senza riavvii. API pubblica anonima ancora HTTP 302 verso Access. Forwarding chiuso e regola SSH temporanea `3FDBF4` rimossa, con insieme originale delle regole NSG ripristinato. La sessione Access autorizzata del MacBook non è stata automatizzata.

Aggiornamento bleed sorgente del 13 dicembre 2026: [CI 49131616527](https://github.com/heph2/lorebound-print-studio/actions/runs/49131616527) riuscita su AMD64/ARM64; infra `043e65f` costruita e attivata su Gengar. Backup completo `pre-source-bleed-20261213T160505Z.tar.gz`, copia off-host privata verificata e integrità SQLite `ok`. Nessun job attivo prima dell’attivazione; quattro progetti JSON invariati, negozio/PostgreSQL/Redis senza riavvii. API reale accetta il progetto CTS a 1200 DPI con crop sorgenti e bleed 500 µm, restituendo lo stesso layout/pretaglio verificato localmente senza salvarlo in produzione. Campo overspray e avviso verificati nella UI ARM64 tramite forwarding privato, senza modifiche ai progetti o comandi hardware. Container healthy, stack/tunnel attivi, API pubblica anonima ancora HTTP 302 verso Access. Forwarding chiuso e regola SSH temporanea rimossa, insieme originale NSG ripristinato. Non è una prova di stampa Omni o di sessione Access autorizzata sul MacBook.

Correzione maschere Omni del 13 dicembre 2026: [CI 49135479025](https://github.com/heph2/lorebound-print-studio/actions/runs/49135479025) riuscita; infra `082b3b7` attivata dopo backup completo `pre-transparent-masks-20261213T164056Z.tar.gz`, copiato off-host e verificato con integrità SQLite `ok`. Cinque progetti JSON invariati, nessun job attivo prima del deploy, negozio/PostgreSQL/Redis senza riavvii. Un nuovo export reale del progetto Dark Indigo esistente, senza reimportare le sei sorgenti opache, produce quattro PNG maschera identici ai file trasparenti verificati localmente. UI ARM64 esercitata tramite forwarding privato; nessun errore JavaScript, comando hardware o modifica progetto. Container healthy, stack/tunnel attivi, API pubblica anonima HTTP 302 verso Access. Browser/forwarding chiusi e regola SSH temporanea rimossa, insieme NSG originale ripristinato. I vecchi export rimangono immutabili: rigenerarli per ottenere alpha anziché sfondo opaco.

La regola SSH aggiunta per il deploy consentiva solo l’IP corrente della workstation e viene rimossa al termine. Il traffico web continua sul tunnel. L’autenticazione macchina della [CLI](cli.md) è stata rimandata; il dominio non ha policy di bypass.

## Hosting con Caddy sull’host

1. Configura DNS e firewall per HTTPS, non per la porta 8080.
2. Copia `.env.example` in `.env`, imposta `APP_ORIGIN=https://print.example.com` (origine esatta, senza slash), quindi avvia il servizio.
3. Installa Caddy sull’host e usa [Caddyfile.example](../deploy/Caddyfile.example). Imposta nell’ambiente del servizio Caddy `STUDIO_DOMAIN`, `STUDIO_USER` e `STUDIO_PASSWORD_HASH`, generato con `caddy hash-password`. Non versionare credenziali o hash operativi.
4. Il proxy termina TLS e autentica **tutte** le richieste, API/download/SSE inclusi. Deve mantenere lo streaming SSE senza buffering. `flush_interval -1` è incluso nell’esempio.
5. Verifica dall’esterno: richiesta anonima rifiutata, pagina e API disponibili solo dopo login; crea un progetto e riavvia per controllare la persistenza.

Il controllo Host/Origin del backend è una difesa contro richieste cross-site e DNS rebinding, **non** sostituisce l’autenticazione. `APP_ORIGIN` autorizza il dominio del proxy ma non lo rende sicuro da solo. Non fidarti di header Origin come credenziali.

Se Caddy è in un container, `127.0.0.1` indica quel container: usa una rete Docker privata e `reverse_proxy studio:8080`, senza pubblicare la porta backend. Adatta l’esempio all’infrastruttura scelta.

## Immagine GHCR

La workflow `.github/workflows/ci.yml` verifica test Go, controllo Astro/TypeScript e build immagine. Su `main`/tag pubblica `ghcr.io/heph2/lorebound-print-studio` con tag `latest`, `sha-…` e versione quando presente. Ogni tag pubblicato punta a un manifest multiarch con immagini `linux/amd64` e `linux/arm64`: le build usano rispettivamente runner nativi `ubuntu-latest` e `ubuntu-24.04-arm`, mantenendo CGO e libvips nativi, senza cross-compilazione o emulazione. I digest delle due piattaforme vengono riuniti solo dopo il completamento di entrambe le build; Docker seleziona automaticamente l’architettura dell’host. Per deploy ripetibili preferisci il digest del manifest multiarch o un tag SHA verificato, non `latest`.

Dopo il primo push riuscito verifica la visibilità del package GHCR: un repository pubblico non garantisce da solo un package pubblico. Pubblicazione richiede i permessi GitHub Packages del token della workflow. Non servono secret cloud o credenziali di deploy nel repository.

```sh
docker pull ghcr.io/heph2/lorebound-print-studio:latest
docker run -d --name lorebound-print-studio \
  --restart unless-stopped --init --read-only \
  --tmpfs /tmp:rw,size=256m,mode=1777 \
  --memory 2g --cpus 2 --pids-limit 128 \
  --cap-drop ALL --security-opt no-new-privileges:true \
  -p 127.0.0.1:8080:8080 \
  -v lorebound-studio-data:/data \
  -e APP_ORIGIN=https://print.example.com \
  ghcr.io/heph2/lorebound-print-studio:latest
```

La raggiungibilità effettiva di un dominio e l’autenticazione dipendono dall’operatore. Nessun endpoint pubblico è creato automaticamente.

## Backup e aggiornamento

Dal progetto puoi scaricare un backup portabile con JSON + soli originali referenziati e ripristinarlo come nuovo progetto. Il ripristino controlla hash e percorsi; non importa export vecchi. Limite del backup portabile: 120 MiB di originali, richiesta ripristino 128 MiB.

Per conservare tutta la libreria, revisioni e job, fai un backup **a servizio fermo** dell’intero volume. Non copiare soltanto `studio.db` mentre SQLite usa WAL.

```sh
mkdir -p backups
docker compose stop studio
docker run --rm \
  -v lorebound-print-studio_studio-data:/source:ro \
  -v "$PWD/backups:/backup" \
  debian:trixie-slim \
  tar -C /source -czf /backup/studio-volume.tar.gz .
docker compose start studio
```

Conserva i backup fuori dal repository, con permessi restrittivi e cifratura adatta ai tuoi artwork. Non usare il file appena creato come unico backup: spostalo su un supporto separato.

Prima di aggiornare: fermare i runner macchina e assicurarsi che non vi siano tagli in corso; backup volume, `git pull`, `docker compose up -d --build`. Le migrazioni SQLite sono transazionali. Un export interrotto dal riavvio è marcato fallito e può essere rigenerato; un job macchina attivo diventa **incerto e non viene ridistribuito**: ispezionare macchina/materiale, non riavviare automaticamente il taglio. Per rollback ripristina insieme immagine precedente e backup del volume compatibile; non presumere downgrade automatici dello schema. Configurazioni e journal privati dei bridge locali non risiedono nel volume server: conservarli separatamente senza versionarli.

## Colore e risorse

Originali conservati byte-per-byte, ICC incluso. Preview e artwork esportati vengono orientati EXIF e convertiti in sRGB tramite libvips; nessuna conversione CMYK arbitraria. Le maschere importate sono dati di copertura, quindi non ricevono trasformazioni ICC di tono. TIFF/WebP vengono trattati come immagini singole, non come collezioni multipagina/animate.

Una sola esportazione attiva, quattro in coda, due preview concorrenti; canvas limitato a 150 MP e sorgente/immagine ricampionata a 50 MP. I DPI possono essere interi da 72 a 1200; il controllo usa le dimensioni pixel effettivamente arrotondate, senza riduzione automatica. A4 a 1200 DPI è 9921×14031 px. I PNG sono processati per layer, non tutti i fogli in memoria. L’immagine imposta `GOMEMLIMIT=1GiB`, un limite **morbido** per l’heap Go; non include tutte le allocazioni native di libvips e non sostituisce il limite Docker di 2 GiB. Per eseguire il binario fuori da Docker imposta lo stesso ambiente e prevedi almeno le risorse della configurazione fornita. Nessun garbage collector automatico cancella i tuoi originali o le revisioni: controlla lo spazio del volume.

## Primo artefatto verificato

La prima CI è passata e il download anonimo dell’immagine è stato verificato. Per usare esattamente quell’artefatto invece del tag mobile `latest`:

```sh
docker pull ghcr.io/heph2/lorebound-print-studio@sha256:77ab1f57bf2ba06b328045e8324c28cc3d38fea6f00c00c65f80b74210c2453e
```

Questo è un artefatto storico del codice `0748b61`, solo AMD64. Il deploy pubblico attuale usa il digest multiarch indicato nella sezione dedicata sopra; l’esempio Caddy è un’alternativa generica, non il percorso attivo su Gengar.

