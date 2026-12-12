# Bridge locale Silhouette Cameo 5

Il bridge collega LBS alla Cameo tramite **Bluetooth LE**, con RFCOMM classico opzionale. Il computer vicino alla macchina avvia connessioni HTTPS in uscita verso LBS: nessuna porta locale aperta, estensione browser o eccezione CORS. Omni O1 rimane manuale, con i PNG del jig Fusion.

Questa è la modalità **alternativa** nella scheda Macchine. Per usare LBS dal MacBook senza installare nulla, vedere [collegamento diretto da Chrome via Web Bluetooth](silhouette-browser.md). Non eseguire contemporaneamente bridge e browser sulla stessa Cameo.

**Il software non certifica taglio, materiale o precisione fisica.** La prima prova deve essere sorvegliata, su materiale di scarto; preferire una penna compatibile prima della lama. Il caricamento del tappetino è manuale. Non vengono caricati/espulsi automaticamente supporti né aggiornati firmware.

## Installazione su Linux/NixOS

Dal checkout aggiornato:

```sh
nix build .#bridge
./result/bin/lbstudio-bridge doctor
```

Oppure `nix run .#bridge -- doctor`. Il pacchetto include Python, bleak, pyusb, libusb1, cloudflared e il driver esterno fissato alla revisione `bd63aa85efcfdb37e4a62aeb8c2a3b007bcd3025`. Su Linux il servizio Bluetooth/BlueZ deve essere attivo e l’utente deve poterlo usare tramite D-Bus. L’inclusione di `bluetoothctl` non abilita automaticamente il servizio di sistema. Su macOS occorre autorizzare l’accesso Bluetooth al terminale; il flake espone anche `aarch64-darwin`, ma questa piattaforma non è stata provata qui. Il client richiede API POSIX (`fcntl`): Windows nativo non è attualmente supportato.

Senza Nix: usare un ambiente Python 3.10+ privato, installare `bridge/requirements.txt` e un checkout pulito di [inkscape-silhouette](https://github.com/fablabnbg/inkscape-silhouette) alla revisione esatta sopra. Eseguire `python bridge/lbs_bridge.py --driver-path /percorso/inkscape-silhouette doctor`; sostituire quel prefisso ai comandi sotto. Non usare un driver `main` non fissato.

Il driver esterno è **GPLv2**, include il proprio `LICENSE` nel pacchetto Nix ed è disponibile nel repository upstream alla revisione indicata. Non è stato copiato nel codice applicativo; questo non costituisce una valutazione legale delle condizioni di distribuzione. La licenza dell’app rimane da scegliere.

## Associare il computer a LBS

1. Aprire **Macchine** in LBS e creare un bridge con un nome riconoscibile.
2. Copiare ID e token mostrato una sola volta. Il token è una credenziale: non inserirlo in argomenti shell, URL, screenshot o issue.
3. Per il server pubblico, autenticarsi con il proprio indirizzo autorizzato:

```sh
cloudflared access login https://studio.lorebound.shop
./result/bin/lbstudio-bridge pair \
  --url https://studio.lorebound.shop \
  --bridge-id ID_MOSTRATO_DA_LBS --cloudflared
```

Il token del bridge viene richiesto con input nascosto. `--access-session` permette invece l’inserimento nascosto di una sessione Cloudflare Access autorizzata; `CF_ACCESS_TOKEN` può fornire una sessione corrente. Non viene creata alcuna policy di bypass. Alla scadenza della sessione Access, rinnovare il login e ripetere `pair` con il token conservato privatamente oppure revocare il vecchio bridge e crearne uno nuovo se il token non è più disponibile. Una sessione persa interrompe il runner, non riavvia tagli.

Per LBS locale si può usare `--url http://127.0.0.1:8088` senza `--cloudflared`. HTTP con credenziali è rifiutato fuori da loopback, così come i redirect di autenticazione.

Configurazione predefinita: `$XDG_CONFIG_HOME/lorebound-studio/bridge/config.json`, normalmente `~/.config/lorebound-studio/bridge/config.json`, modo **0600**, directory dedicata **0700**. Il file contiene token applicativo e, se presente, sessione Access; non va versionato o condiviso. `--config /percorso/config.json` precede il sottocomando. Il token applicativo è valido solo sugli endpoint del bridge; non può confermare tagli o modificare progetti. In LBS **Revoca** invalida il token e annulla i job non ancora presi in carico: non ferma una macchina già in movimento.

## Scoperta e verifica della macchina

Chiudere connessioni concorrenti di Silhouette Studio alla macchina. Accendere Bluetooth e Cameo, senza avviare un taglio.

```sh
./result/bin/lbstudio-bridge scan --transport ble
./result/bin/lbstudio-bridge run
```

Il primo comando esegue soltanto discovery, senza collegarsi o inviare tagli. Il secondo espone presenza e discovery da **Macchine**, in sola lettura. Non sceglie automaticamente una macchina. Copiare l’identificatore esatto restituito: su alcuni sistemi è un UUID, non un MAC.

Per il probe dalla UI, fermare il runner e riavviarlo selezionando quell’identificatore:

```sh
./result/bin/lbstudio-bridge run --device IDENTIFICATORE --transport ble
```

Selezionare lo stesso dispositivo in LBS e richiedere **Verifica**. La connessione BLE può inizializzare/resettere la sessione: il probe **non è garantito passivo**, anche se non invia percorsi di taglio. Usarlo solo con macchina libera e operatore presente. In alternativa il comando locale `probe --device IDENTIFICATORE --transport ble` esegue la stessa verifica di modello/firmware/stato senza un job remoto.

RFCOMM è una scelta esplicita, non un fallback silenzioso: abbinare prima la macchina tramite gli strumenti del sistema, poi usare `--transport bluetooth --device AA:BB:CC:DD:EE:FF`. La presenza del Bluetooth non garantisce che la macchina esponga quel trasporto. Nessun fallback USB automatico.

## Preparare e confermare il pretaglio

1. Salvare un progetto nel workflow **Pre-taglio → Fusion · Omni Mini · 5 carte**. La sorgente è lo stesso layout dei file `precut/sheet-*.svg`/DXF: A4 210×297 mm, fino a nove sagome chiuse, **senza crocini**. Non vengono inviati artwork, guide o file SVG arbitrari.
2. In **Macchine**, scegliere bridge e dispositivo verificato, foglio di pretaglio e impostazioni. Sono disponibili holder 1, tappetino Cameo 12×12, AutoBlade o penna; velocità 1–10, forza 1–33, profondità 0–10, passate 1–10. La penna richiede profondità zero. Sono limiti conservativi del software, **non preset validati per il materiale**. AutoBlade deve essere riconosciuta nel holder 1 prima dell’esecuzione.
3. Preparare l’anteprima: non muove la macchina e funziona anche con runner non armato. Controllare sagome, origine, dimensioni e parametri. Il piano fotografa revisione del progetto, dispositivo e impostazioni; cambiandoli occorre prepararlo nuovamente.
4. Fissare lo scarto A4 sul tappetino, senza adattamento di scala, e caricarlo manualmente nel verso corretto. Assicurare spazio libero per la corsa. Per una prima prova misurare origine, dimensioni e angoli prima di tagliare materiale utile.
5. Fermare il runner di sola lettura e armarlo esplicitamente sul computer locale:

```sh
./result/bin/lbstudio-bridge run --device IDENTIFICATORE --transport ble \
  --allow-cut --arm-seconds 300
```

6. Preparare nuovamente se il piano è scaduto, verificare l’anteprima e spuntare la conferma di caricamento nella UI. Solo allora inviare il taglio. Il piano scade dopo **120 secondi** dalla preparazione; la finestra locale è limitata a **900 secondi** e non persiste al riavvio. La scadenza dell’armamento impedisce nuovi tagli, non è un arresto della corsa già iniziata.
7. Sorvegliare il job. **Completato** significa che il dispositivo ha riportato `ready`, non che il taglio o l’allineamento siano riusciti. Verificare fisicamente prima di produrre. Caricare poi le carte tagliate nel jig seguendo `loading.csv`: cinque tasche per caricamento, registrate a sinistra e in basso. Importare in xTool i PNG full-canvas 324×107,9 mm mantenendo XY comuni per bianco, colore e vernice.

## Errori, riavvio e arresto

Ogni job è immutabile e identificato da SHA-256. Server e journal SQLite locale impediscono la ridistribuzione/riesecuzione automatica: **non esiste retry del taglio**. Il journal `config.json.ID_BRIDGE.journal.sqlite3` non va cancellato per sbloccare un job incerto. Ogni associazione ha un journal distinto; un solo runner può usare la stessa configurazione. Al riavvio il client legge lo stato remoto del proprio job: riconcilia gli esiti terminali senza modificarli né rieseguire la macchina, e marca incerti quelli ancora attivi.

La UI annulla soltanto job preparati o in coda. Dopo la presa in carico, **usare i pulsanti fisici Pause/Cancel della Cameo per fermare il movimento**. Chiudere browser, runner o rete non svuota necessariamente il buffer della macchina. Un errore dopo l’interazione, un ACK perso o un riavvio del server rendono il risultato **incerto**; ispezionare macchina e materiale prima di creare deliberatamente un nuovo piano. Nessuna ripresa automatica dopo un crash.

Le prove software e l’eventuale discovery radio non sostituiscono verifica del firmware della propria macchina, precisione del tappetino, profondità, forza, numero di passate e allineamento nel jig. Registrare risultati e foto in [hardware e calibrazione](hardware.md).
