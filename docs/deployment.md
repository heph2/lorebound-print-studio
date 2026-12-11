# Build, distribuzione e backup

## Confini

Applicazione single-user con accesso completo ai progetti da chi può raggiungerla. Non include account, multi-tenancy o autenticazione applicativa. Non esporre direttamente la porta 8080 a Internet. Per hosting remoto usare HTTPS e autenticazione sul reverse proxy, oppure una VPN privata. SQLite richiede un volume locale persistente, una sola istanza; non usare un filesystem di rete o più repliche.

Non è una SPA distribuibile su GitHub Pages/Vercel statico: il backend Go rende gli export e conserva dati e originali. Una VM Docker o un servizio container con volume persistente è sufficiente; nessuna dipendenza cloud obbligatoria.

## Build dal codice

```sh
docker compose build
docker compose up -d
```

L’immagine contiene Go, frontend statico e libvips runtime. Esegue come UID/GID `10001:10001`, con root filesystem read-only, directory temporanea in tmpfs, capacità Linux rimosse e limite memoria 2 GiB. La porta è pubblicata solo su loopback. `docker compose ps` espone l’healthcheck; `/api/health` risponde senza richieste esterne.

Il volume Compose `studio-data` contiene `studio.db`, WAL, `assets/` ed `exports/`. Con il nome directory predefinito Docker lo chiama `lorebound-print-studio_studio-data`. Se cambi nome progetto Compose, cambia anche il nome del volume. I bind mount personalizzati devono essere scrivibili da UID 10001.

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

Prima di aggiornare: backup volume, `git pull`, `docker compose up -d --build`. Le migrazioni SQLite sono transazionali. Un job interrotto dal riavvio è marcato fallito; riavvialo dall’interfaccia. Per rollback ripristina insieme immagine precedente e backup del volume compatibile; non presumere downgrade automatici dello schema.

## Colore e risorse

Originali conservati byte-per-byte, ICC incluso. Preview e artwork esportati vengono orientati EXIF e convertiti in sRGB tramite libvips; nessuna conversione CMYK arbitraria. Le maschere importate sono dati di copertura, quindi non ricevono trasformazioni ICC di tono. TIFF/WebP vengono trattati come immagini singole, non come collezioni multipagina/animate.

Una sola esportazione attiva, quattro in coda, due preview concorrenti; canvas limitato a 150 MP e sorgente/immagine ricampionata a 50 MP. I DPI possono essere interi da 72 a 1200; il controllo usa le dimensioni pixel effettivamente arrotondate, senza riduzione automatica. A4 a 1200 DPI è 9921×14031 px. I PNG sono processati per layer, non tutti i fogli in memoria. L’immagine imposta `GOMEMLIMIT=1GiB`, un limite **morbido** per l’heap Go; non include tutte le allocazioni native di libvips e non sostituisce il limite Docker di 2 GiB. Per eseguire il binario fuori da Docker imposta lo stesso ambiente e prevedi almeno le risorse della configurazione fornita. Nessun garbage collector automatico cancella i tuoi originali o le revisioni: controlla lo spazio del volume.

## Primo artefatto verificato

La prima CI è passata e il download anonimo dell’immagine è stato verificato. Per usare esattamente quell’artefatto invece del tag mobile `latest`:

```sh
docker pull ghcr.io/heph2/lorebound-print-studio@sha256:77ab1f57bf2ba06b328045e8324c28cc3d38fea6f00c00c65f80b74210c2453e
```

Il digest corrisponde al codice `0748b61`. Le modifiche successive a sola documentazione non cambiano l’immagine. Non è stato effettuato un deploy su dominio pubblico: l’esempio Caddy richiede ancora DNS e credenziali operativi.

