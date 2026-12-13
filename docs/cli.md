# CLI locale

`cli/lbstudio.py` usa Python 3.10+ e la sola libreria standard. È eseguibile direttamente; sulla workstation il comando `lbstudio` è un symlink al file nel repository. `--help` funziona anche senza configurazione o rete.

## Connessione

Il dominio predefinito è `https://studio.lorebound.shop`. Per il container locale o un forwarding SSH specifica `--url` **prima** del comando:

```sh
lbstudio --url http://localhost:8088 health
ssh -N -L 18081:127.0.0.1:8081 gengar
lbstudio --url http://127.0.0.1:18081 projects list
```

Il secondo esempio richiede SSH autorizzato nel firewall OCI; non apre il backend a Internet. Per non ripetere l’opzione puoi impostare `LOREBOUND_STUDIO_URL`. L’URL accetta soltanto un’origine HTTP(S), senza credenziali, percorso o query.

### Cloudflare Access

L’autenticazione macchina dedicata è stata rimandata su richiesta dell’operatore. La CLI non aggira il login e non usa il token che amministra Cloudflare.

Supporta un token di sessione Access autorizzata attraverso `CF_ACCESS_TOKEN`, oppure una coppia `CF_ACCESS_CLIENT_ID` / `CF_ACCESS_CLIENT_SECRET` se in futuro viene autorizzato un service token. Una sessione personale scade secondo la durata impostata in Access; non viene rinnovata automaticamente. Non inserire segreti negli argomenti della shell, nei file del progetto o in Git.

Configurazione facoltativa: `~/.config/lorebound-studio/cli.json` (o `$XDG_CONFIG_HOME/lorebound-studio/cli.json`). Campi supportati: `base_url`, `access_token`, `access_client_id`, `access_client_secret`. Se contiene credenziali deve avere permessi **0600**. `--config` o `LOREBOUND_STUDIO_CONFIG` scelgono un altro file; le variabili d’ambiente di autenticazione prevalgono sul file. `--url` prevale su `LOREBOUND_STUDIO_URL` e sulla configurazione.

Le credenziali non vengono inviate su HTTP non locale. I redirect non vengono seguiti: una risposta di login produce un errore, senza inoltrare segreti ad altri host.

## Comandi

Negli esempi, `PROJECT_ID`, `JOB_ID` e i nomi dei file indicano i valori da scegliere. I comandi restituiscono JSON su stdout; avanzamento/errori vanno su stderr. Exit code 0 = successo, 1 = errore operativo, 2 = sintassi errata, 130 = interruzione.

```sh
lbstudio projects list
lbstudio projects create "Mazzo foil"
lbstudio projects get PROJECT_ID
lbstudio projects duplicate PROJECT_ID
lbstudio projects archive PROJECT_ID

lbstudio assets list
lbstudio assets upload front.png back.png
lbstudio import PROJECT_ID carte.zip
lbstudio sample PROJECT_ID

lbstudio profiles
lbstudio projects set PROJECT_ID --dpi 900
lbstudio projects set PROJECT_ID --registration silhouette-a4-87c56d0e-v1
lbstudio projects set PROJECT_ID --registration none
lbstudio jigs
lbstudio projects set PROJECT_ID --jig fusion-omni-mini-5-v1 --dpi 600
lbstudio projects set PROJECT_ID --jig none
lbstudio layout PROJECT_ID
lbstudio preflight PROJECT_ID

lbstudio export PROJECT_ID --output fogli.zip
lbstudio export PROJECT_ID --no-wait
lbstudio jobs get JOB_ID
lbstudio jobs cancel JOB_ID
lbstudio jobs download JOB_ID fogli.zip

lbstudio backup PROJECT_ID progetto.zip
lbstudio restore progetto.zip
```

Selezionare un riferimento imposta le sue dimensioni fisiche; rimuoverlo non modifica automaticamente il formato corrente. Gli export restano bozze, come nell’app. L’export atteso segue gli eventi SSE; `--no-wait` restituisce subito il job. Interrompere la CLI **non annulla** un export già inviato: usa `jobs cancel`. `--timeout` regola il timeout socket, predefinito 120 secondi.

`jigs` elenca i profili dei supporti pretagliati. `--jig fusion-omni-mini-5-v1` configura il jig Fusion a cinque tasche: canvas 324×107,9 mm, carta 63×88 mm, bleed iniziale zero, nessun crocino, offset/esclusioni azzerati. `--jig none` torna a un A4 normale. `--jig` e `--registration` sono mutuamente esclusivi nella stessa chiamata. Quantità, immagini e DPI non vengono ridotti per adattare le carte. Il layout restituisce caricamenti da cinque e fogli A4 di pretaglio separati; lo ZIP include DXF/SVG equivalenti, PNG e distinta. [Procedura fisica e calibrazione](../hardware/fusion-omni-mini-5/README.md).

I download vengono scritti in un file temporaneo privato e pubblicati solo dopo la ricezione completa. Un download fallito non sovrascrive il file precedente.

### Modificare carte e altri campi

`projects update` invia il progetto JSON completo, inclusa la revisione letta. Puoi cambiare quantità, artwork, maschere, esclusioni, offset e le altre impostazioni già esposte dall’API:

```sh
lbstudio projects get PROJECT_ID > progetto.json
# Modifica progetto.json mantenendo ID e revisione.
lbstudio projects update PROJECT_ID --file progetto.json
```

Per una sorgente con bleed incluso, il manifest di importazione può specificare `source_crop: {"x":24,"y":24,"width":3000,"height":4157}` nei pixel dell’originale orientato: l’import imposta `bleed_mode:"source"` su quel lato. Le coordinate dipendono dalla sorgente, non dal DPI del progetto. Per abilitare 0,5 mm di overspray sul jig, dopo averlo selezionato modifica `geometry.bleed` a `500` nel JSON e invialo con `projects update`; il server verifica canvas, impronte ed esclusioni. `restore` ripristina invece insieme crop, immagini e impostazioni dal backup. [Dettagli e limiti](../README.md#sorgenti-con-bleed-già-incluso-per-esempio-card-texture-studio).

Il server rifiuta una revisione superata con HTTP 409. La CLI non la sostituisce con quella nuova e non sovrascrive modifiche concorrenti. Importazioni ed export leggono invece la revisione corrente prima di avviare l’operazione.

Per tutti gli altri endpoint:

```sh
lbstudio api GET /api/health
lbstudio api POST /api/layout --file progetto.json
lbstudio api PATCH /api/projects/PROJECT_ID --file progetto.json
```

`api` accetta anche `--json` per un corpo JSON, `--file -` per stdin e `--output` per risposte binarie. I percorsi devono iniziare con `/api/`; non accetta URL assoluti. Vedi [contratti API](contracts.md).

## Verifiche

```sh
python3 -m unittest discover -s cli/tests
```

I test permanenti coprono la mancata propagazione delle credenziali sui redirect e la conservazione dei download precedenti in caso di risposta troncata. Il flusso reale progetti → campioni → riferimento/DPI → export SSE → download → backup/ripristino è stato esercitato sulla VM ARM64 tramite forwarding SSH, inclusi conflitti di revisione. L’autenticazione macchina sul dominio pubblico non è stata configurata né dichiarata verificata.
