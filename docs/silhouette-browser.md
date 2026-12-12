# Cameo 5 da Chrome sul MacBook

La modalità **Browser** in **Macchine** collega direttamente Chrome alla Cameo tramite Bluetooth LE. LBS conserva progetti e piani su Gengar; il MacBook invia i comandi alla macchina. **Non occorrono Terminale, Python, Nix, estensioni o un token da copiare.** Il bridge locale rimane un’alternativa separata, non un requisito del percorso browser.

## Requisiti e confini

- Chrome desktop aggiornato su macOS, Bluetooth attivo e Mac vicino alla Cameo. La funzione dipende dalle API effettivamente disponibili, non dal modello Intel/Apple Silicon.
- Aprire **https://studio.lorebound.shop**, accedere tramite Cloudflare Access e autorizzare Chrome a usare Bluetooth quando macOS lo richiede. Nessuna eccezione Access o porta locale viene aperta.
- Safari e Firefox non espongono Web Bluetooth. Se il controllo nell’app segnala funzionalità mancanti, non esiste un collegamento browser funzionante: usare Chrome o il [bridge alternativo](silhouette-bridge.md). Su Linux Web Bluetooth può richiedere flag sperimentali; non è il percorso Mac consigliato.
- IndexedDB e Web Locks devono essere utilizzabili: il primo conserva un registro locale dei tentativi, il secondo impedisce il controllo contemporaneo da più schede della stessa origine/profilo. Non cancellare i dati del sito per tentare di ripetere un taglio incerto.
- Chiudere connessioni concorrenti di Silhouette Studio o del bridge alla macchina. Tenere il Mac sveglio e la scheda visibile durante il taglio. La richiesta di wake lock, quando disponibile, non garantisce continuità in caso di sospensione o chiusura del coperchio.

**Supporto software non significa calibrazione fisica.** La propria Cameo, firmware, materiale, parametri e origine sul tappetino richiedono una prova sorvegliata. Omni O1 non è controllata da questa modalità.

## Collegare e verificare

1. Aprire **Macchine** e scegliere il collegamento dal browser.
2. Premere il pulsante di connessione. Chrome mostra il proprio selettore: scegliere esplicitamente la Cameo. Non vengono selezionati automaticamente dispositivi trovati nelle vicinanze.
3. LBS apre il servizio BLE e verifica famiglia firmware e stato. La sola scritta pubblicizzata “CAMEO” non autorizza il taglio. Dispositivi, risposte o stati non riconosciuti vengono rifiutati.
4. Controllare identificativo e firmware mostrati. L’identificatore Web Bluetooth è opaco e dipende da browser/origine; non è necessariamente il MAC e non coincide necessariamente con quello del bridge Python.

La connessione può inizializzare/resettere la sessione BLE: non va considerata un’operazione garantita senza effetti meccanici. Farla con macchina libera e operatore presente. Non vengono inviati percorsi di taglio durante la connessione. La sessione applicativa dura al massimo 15 minuti; riconnettersi se scade prima di un nuovo lavoro. Le credenziali tecniche della sessione rimangono in memoria nella scheda e non vengono salvate in IndexedDB.

## Pretagliare senza crocini

1. Aprire un progetto salvato e selezionare **Pre-taglio → Fusion · Omni Mini · 5 carte**. Il piano contiene solo le sagome dei supporti vuoti su A4 210×297 mm, fino a nove per foglio, senza crocini, artwork o guide.
2. In **Macchine** scegliere il foglio A4 e impostare velocità, forza, profondità e passate. Sono gli stessi limiti conservativi del bridge: holder 1, tappetino 12×12, AutoBlade o penna; velocità 1–10, forza 1–33, profondità 0–10, passate 1–10. La penna richiede profondità zero. I valori iniziali non sono preset per il proprio materiale.
3. Preparare l’anteprima. Verificare numero di sagome, foglio, dimensioni, impostazioni e hash del piano. Le curve derivano dalla stessa geometria di `precut/sheet-*.svg`/DXF; non si importano comandi o tracciati arbitrari. La preparazione non muove la macchina.
4. Fissare un foglio di scarto al tappetino e caricarlo manualmente nel verso corretto. Per la prima prova preferire una penna compatibile, se disponibile; misurare poi origine, scala e angoli prima di usare la lama sul materiale utile.
5. Confermare il caricamento e premere il pulsante di avvio. Il piano scade dopo **120 secondi** dalla preparazione; se cambiano progetto, revisione, foglio, dispositivo o parametri va preparato nuovamente.
6. LBS registra il tentativo in IndexedDB, ottiene dal server l’autorizzazione monouso e solo dopo avvia l’invio alla Cameo. Un secondo clic o un ricaricamento non rilancia lo stesso piano. Durante l’invio navigazione e modifiche dell’app sono bloccate.
7. **Completato** indica che la macchina ha riportato `ready`, non che precisione e risultato fisico siano corretti. Sorvegliare il taglio e misurare il provino.

## Dopo il taglio: jig e stampa

Le sagome A4 sono separate dai caricamenti del jig: nove carte producono due batch di stampa **5+4**, non nove tasche. Seguire `loading.csv`, accostare le carte a sinistra e in basso, con gli incavi circolari del jig in alto. Per il retro girare ogni carta individualmente e rimetterla nella stessa tasca.

LBS continua a esportare i PNG full-canvas **324×107,9 mm** per bianco, colore e vernice, fronte e retro. Importarli in xTool Studio mantenendo dimensioni e origine XY comuni: White Only + Print by grayscale → Color Only → Varnish Only + Print by grayscale. Non applicare ritagli, adattamenti o Smart Mask indipendenti ai singoli canali. Non viene creato o inviato un job multicanale nativo Omni.

## Interruzioni e arresto

**Per fermare una corsa già iniziata usare Pause/Cancel fisici sulla Cameo.** Disconnessione, chiusura della scheda, revoca o perdita di rete non svuotano necessariamente il buffer della macchina.

- Un piano preparato può essere annullato senza invio. Un job già avviato non è cancellato fisicamente dalla UI.
- Disconnessione, scheda nascosta/sospesa, errore di scrittura o risposta persa interrompono gli ulteriori invii e possono produrre **esito incerto**. Non esiste riconnessione o reinvio automatico dei movimenti.
- Dopo un refresh il registro locale riconcilia soltanto i propri job col server; un lavoro rimasto attivo viene marcato incerto, non rimesso in coda. La cronologia condivisa non autorizza a ripetere lavori di altre schede.
- Un riavvio del server invalida le sessioni browser e marca incerti i job attivi. Ispezionare macchina/materiale prima di creare deliberatamente un nuovo piano.
- Il blocco tra schede vale per la stessa origine e profilo Chrome: non coordina altri browser, profili, Silhouette Studio o altri computer. Evitare controller concorrenti.

## Protocollo, licenze e stato

Il percorso Web Bluetooth usa i riferimenti di protocollo di [CameoCut](https://github.com/bob-takuya/cameo-cut/tree/e09d1412d51dda80dd7e66995333c7d6b5668d17), revisione fissata, con licenza MIT e [avviso distribuito nell’app](../frontend/public/licenses/cameo-cut.txt). Non viene incluso nel bundle browser il driver GPLv2 usato dal bridge Python. La licenza complessiva di LBS resta da scegliere.

Chrome documenta [Web Bluetooth su macOS, HTTPS e selezione tramite gesto dell’utente](https://developer.chrome.com/docs/capabilities/bluetooth); MDN mantiene i [dati di compatibilità](https://github.com/mdn/browser-compat-data/blob/main/api/Bluetooth.json). La disponibilità delle API non dimostra l’esito di un taglio reale.

La valutazione di una futura app nativa è tracciata in [HEP-29](https://linear.app/heph2/issue/HEP-29): non viene installata né implementata in questo incremento. Integrazione browser: [HEP-28](https://linear.app/heph2/issue/HEP-28); prove fisiche: [HEP-23](https://linear.app/heph2/issue/HEP-23). Vedi [registro delle verifiche effettivamente eseguite](verification.md).
