# Lorebound Print Studio

Preparazione locale di fogli di carte personalizzate: importazione, retro predefinito e override, maschere bianco/vernice, bleed, impaginazione duplex ed export allineati. Go + SQLite + libvips, interfaccia Astro/React/Konva. Nessun servizio cloud o CDN richiesto durante l’uso.

**Solo bozze: il workflow fisico Cameo 5 / Omni O1 non è ancora verificato.** Non vengono generati crocini proprietari né inviati comandi alle macchine. I file esportati sono asset di interscambio, non job macchina certificati.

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

## Flusso

1. Crea un progetto; carica i tuoi PNG/JPEG/WebP/TIFF oppure l’esempio geometrico originale incluso nell’app.
2. Importa immagini multiple o ZIP. Rivedi nomi, assegnazioni e avvisi sui duplicati. Gli originali rimangono invariati, identificati da SHA-256.
3. Imposta quantità, retro predefinito/override, fit/fill, bleed e maschere indipendenti. Nessuna sotto-base bianca viene aggiunta automaticamente.
4. Controlla fogli, esclusioni, duplex e preflight. La geometria resta in micrometri interi; la dimensione di taglio non viene ridotta per far entrare più carte.
5. Genera una **bozza** a 300 o 600 DPI. Ogni foglio contiene sei PNG full-page allineati, SVG di taglio senza crocini, proof PDF a dimensione fisica, anteprima e target di misura. Il manifest include snapshot immutabile, hash, geometria e avvisi. A4 a 600 DPI: **4961 × 7016 px**.

Il proof PDF è ridotto in risoluzione e non sostituisce i PNG finali. Le simulazioni foil non sono prove colore. Stampare sempre al 100%, senza adattare alla pagina.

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

Limiti: 128 MiB per richiesta, 256 MiB espansi/1000 voci ZIP, 32 MiB/50 MP per raster, 1000 copie per progetto, 40 MP per canvas. SVG/PDF come artwork, archivi annidati, symlink, traversal e formati sconosciuti sono rifiutati. 1200 DPI è esplicitamente disabilitato per limitare la memoria. Le maschere devono avere proporzioni coerenti con l’artwork.

## Stato e tracciamento

Questo incremento implementa il flusso import-to-export richiesto dall’handoff, non l’intera roadmap. Restano editor pennello/poligoni/feather/morfologia e crop avanzato, layout manuale con slot bloccati, esclusioni poligonali e acquisizione del PDF di riferimento per profili hardware verificati.

- [HEP-22 — flusso locale](https://linear.app/heph2/issue/HEP-22)
- [HEP-23 — verifica fisica](https://linear.app/heph2/issue/HEP-23)
- [HEP-24 — editor avanzato/calibrazione](https://linear.app/heph2/issue/HEP-24)
- [HEP-25 — build/deploy](https://linear.app/heph2/issue/HEP-25)

[Spec originale](lorebound-handoff/SPEC.md) · [Hardware e calibrazione](docs/hardware.md) · [API e architettura](docs/contracts.md) · [Verifiche eseguite](docs/verification.md)

La licenza non è ancora stata scelta; rendere pubblico il repository non concede automaticamente una licenza di riuso.
