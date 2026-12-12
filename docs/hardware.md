# Hardware: stato delle prove e calibrazione

**Nessuna compatibilità macchina è stata verificata fisicamente.** Le bozze contengono file di interscambio; il [controllo diretto da Chrome](silhouette-browser.md) e il [bridge locale alternativo](silhouette-bridge.md) inviano pretagli alla Cameo 5 dopo conferma esplicita, ma non ne certificano precisione o risultato. Omni O1 rimane manuale.

| Evidenza richiesta | Stato |
| --- | --- |
| PDF A4 Print & Cut esportato da Silhouette Studio con crocini reali | Ricevuto `cameo-a5-marks.pdf`; pagina A4 effettiva, profilo raster integrato |
| Versione/edizione Studio, impostazioni crocini, tappetino, orientamento | Non forniti |
| Scala/origine SVG verificata dentro Studio | Non misurata |
| Versione xTool Studio e importazione canali bianco/vernice | Funzione Print by grayscale documentata in Studio 1.11; versione installata e workflow fisico non verificati |
| Lettura sensore su foil, duplex e accuratezza taglio | Non misurati |

Il campo `verified` dei profili resta falso lato server. Non esiste un pulsante per dichiarare verificato un profilo manualmente. Export non-draft rifiutato. Il riferimento reale è disponibile nel profilo immutabile `silhouette-a4-87c56d0e-v1`: riproduce le patch del PDF, non certifica la compatibilità fisica.

Il workflow **pretaglio → jig Fusion** è separato da Print & Cut: taglia supporti vuoti su A4 senza crocini, poi stampa le carte nelle cinque tasche del jig. Non richiede lettura del sensore crocini. Per promuoverlo occorrono invece misure del taglio, fit nelle tasche, origine/altezza del piatto, registro dei canali e flip individuale fronte/retro. I crocini del PDF restano disponibili per il diverso workflow a foglio intero.

## Preparazione Silhouette Studio

1. Conserva il documento Silhouette Studio che ha prodotto il PDF ricevuto, con macchina, orientamento, tappetino e impostazioni dei crocini invariati. Non rigenerare un template differente dopo la stampa.
2. Conserva PDF, hash, screenshot impostazioni e versione/edizione Studio. Dal PDF sono state ricavate le posizioni raster; le zone tratteggiate non sono stampate e richiedono ancora screenshot. Non assumere che crocini SVG generici siano accettati dalla macchina.
3. Prova quante carte **a dimensione piena con bleed indipendente** entrano nelle regioni effettivamente utilizzabili. Nove carte 63×88 con bleed 1 mm occupano 195×270 mm, senza crocini né gap aggiuntivo; non è promessa di nove slot nel profilo reale.
4. Verifica se l’edizione importa SVG (può servire un’edizione a pagamento). Importa `cut.svg` nella stessa pagina/template e controlla dimensione fisica del manifest (210,016×297,011 mm per il riferimento ricevuto) e origine con misure. Il file contiene solo percorsi chiusi di taglio, non crocini o guide. Non tagliare il bordo pagina o i target di calibrazione.
5. Per la prova di scala usa un rettangolo pagina su un layer guida **non di taglio** dentro Studio. Se l’import sposta la geometria, conserva un template calibrato; non applicare offset non misurati. DXF non fornito perché non validato.

### Riferimento ricevuto e prove ancora necessarie

Il [manuale ufficiale Cameo 5, pagina 50](https://www.silhouetteamerica.com/media/wysiwyg/usermanual/cameo5.pdf) richiede di impostare lunghezza e spessore dei crocini in Silhouette Studio. Non esiste quindi un profilo completo identificabile soltanto dal nome della macchina. Il [supporto Print & Cut](https://silhouetteamerica.freshdesk.com/support/solutions/articles/35000273382-basic-edition-features-using-registration-marks) richiede inoltre di non sovrapporre artwork a crocini, aree tratteggiate, bordi di stampa/taglio, e di non cambiare il documento dopo la stampa.

Ricevuto `Downloads/Da-Windows/cameo-a5-marks.pdf`: una pagina da 595,32001×841,92004 punti, cioè **210,015670×297,010681 mm**. Il nome A5 non descrive il formato effettivo. SHA-256: `87c56d0e4cdb1d285e149448cd451a525185bcf27d5043eb7bea18c56b641ced`.

Il PDF Microsoft Print to PDF contiene due JPEG, non percorsi vettoriali. Le tre patch sono ritagli PNG senza ulteriore compressione distruttiva dei pixel RGB decodificati, inclusi gli artefatti JPEG originali; nessun crocino è stato ridisegnato. Trasformazioni PDF, crop in pixel e coordinate fisiche sono registrati in [`profile.json`](../backend/internal/registration/assets/silhouette-a4-87c56d0e-v1/profile.json). Il [PDF originale](../backend/internal/registration/assets/silhouette-a4-87c56d0e-v1/reference.pdf) è conservato integralmente. Le coordinate e il formato sono arrotondati una sola volta al micrometro; a ogni DPI si ricampiona il raster sulla griglia dei PNG di esportazione.

Selezione: **Impostazioni → Profilo e area utile → Registrazione → Silhouette · A4 · riferimento PDF**. Il formato diventa fisso. Crocini soltanto sul fronte, fermi rispetto alla pagina e indipendenti dagli offset artwork; sotto-base bianca su ogni intera patch, vernice zero. Le patch, inclusi gli spazi bianchi, sono escluse dal layout del fronte anche per il bleed. Il retro mantiene le proprie esclusioni personalizzate senza crocini.

Restano necessari:

- Screenshot della pagina intera con zone tratteggiate e del pannello crocini con lunghezza, spessore e distanze; macchina/tappetino selezionati e versione del software.
- Se disponibile, il file `.studio3` corrispondente, conservando invariati pagina e impostazioni.
- Import alla scala/origine corrette, lettura sensore su supporto reale e misure di taglio/duplex.

Non sono state dedotte zone tratteggiate dal PDF vuoto: il layout riserva solo le patch misurate e le esclusioni aggiunte dall’operatore. La capacità di sei slot nella griglia predefinita non dimostra che tutte quelle posizioni siano utilizzabili nel documento Studio.


## Duplex e target

`calibration-front.svg` e `calibration-back.svg` contengono numeri, frecce e riferimenti asimmetrici nelle posizioni dei rispettivi slot. Sono **target di misura generici**, non crocini leggibili da una macchina, non file da tagliare.

- Ribaltamento lungo: `x_back = page_width - x_front - card_width`, Y invariata, prima degli offset lato. Artwork leggibile, non specchiato.
- Ribaltamento corto: stessa riflessione su Y. Controlla orientamento e verso di caricamento con i target asimmetrici prima di usare artwork reali.
- Stampa fronte, lascia asciugare/curare e verifica planarità, ribalta usando una dima e stampa il retro. Osserva contro luce e misura almeno gli angoli e il centro pagina.
- Registra offset fronte/retro solo da misure; eventuale correzione affine richiede più punti e non è implementata. Obiettivo iniziale ≤0,3 mm, non garantito.

Gli offset correnti sono traslazioni della geometria di posizionamento; il taglio usa le coordinate del fronte esportato. Se il workflow fisico richiede offset solo stampa indipendenti dal taglio, va calibrato e modellato esplicitamente prima della produzione.

## Foil, Omni e maschere

1. In [xTool Studio Desktop 1.11](https://support.xtool.com/article/4157) è documentato **Print by grayscale** per un bitmap elaborato con solo bianco, solo vernice o solo fluorescente. Chiaro = più inchiostro, nero e alpha zero = nessuno. Densità (quantità per strato) e layer count (ripetizioni dello strato) sono controlli distinti. Questo conferma la polarità dei nostri PNG, non l’allineamento fisico della macchina dell’operatore.
2. Prepara canali indipendenti sulla stessa pagina: bianco di sotto-base, colore, vernice. Per un provino su foil visto dal lato stampato, verifica la sequenza bianco → colore → vernice, mantenendo il materiale fissato fra eventuali job separati. Assegna ogni maschera al solo inchiostro corretto e attiva Print by grayscale; non stampare il nero della maschera come artwork CMYK.
3. Conserva dimensioni fisiche, canvas e origine XY identici. Disabilita ritagli e adattamenti indipendenti per i singoli canali. Non abilitare inconsapevolmente una sotto-base automatica White+Color sopra un bianco selettivo già predisposto. Il [tutorial Flat ufficiale](https://support.xtool.com/article/3736) descrive White+Color e il numero di passate; non dimostra l’uso automatico delle nostre maschere personalizzate. L’app non crea un job `.xs` né invia l’ordine dei canali alla stampante. La procedura fisica rimane da misurare e registrare.
4. Selezionando il riferimento PDF, i crocini reali ricevono già una patch bianca opaca sotto il raster colore sul foil e nessuna vernice nell’area della patch. Senza riferimento non vengono aggiunti crocini o patch. Opacità, dimensione della patch e lettura del sensore vanno provate sul materiale reale; l’assenza di vernice nel file non dimostra l’esito fisico.
5. Esegui provini di bianco, vernice e sovrapposizione su materiali reali. La simulazione UI non è prova colore, spessore o adesione.

### Dima rimovibile per foglio intero A4

Disponibili [CAD, STL e procedura completa](../hardware/a4-loading-jig/README.md) per piatto standard O1 con tappetino adesivo e foglio nominale 210×297 mm, spessore dichiarato 0,375 mm. Quattro angoli più quattro piastrine incollate, stampabili sulla A1 Mini. Nessuna piattaforma sotto il foglio, nessuna geometria inventata di fissaggio al piatto.

La cornice serve solo al caricamento: accostare il foglio ai bordi sinistro/inferiore, fissarlo al tappetino e sollevare la guida senza spostarlo. **Togliere la guida prima di qualsiasi scansione, misura altezza, movimento testina o stampa.** Non lasciare accessori mobili in macchina. Le coordinate del foglio rispetto alla macchina richiedono riferimenti reali misurati e un provino; Smart Mask indipendenti non sostituiscono il registro comune dei tre PNG.

Verificati digitalmente corpi chiusi, quote/volumi CAD, variazione parametrica e mesh STL; restano da verificare fisicamente planarità, colla, distacco dal tappetino, ripetibilità di caricamento e sovrapposizione degli inchiostri. Questo accessorio non cambia lo stato non verificato dei profili Cameo/Omni.

## Registro da compilare durante i test fisici

Per ogni prova registra data, versione software, PDF/hash riferimento, profilo/versione, DPI, materiale, parametri cura, impostazioni macchina, orientamento/caricamento, misure X/Y ai quattro angoli e centro, successo/fallimento lettura sensore, scostamento taglio e foto. Non promuovere a produzione un profilo finché non passano import, sensore, duplex, maschere e taglio.

Tracciamento: [HEP-23](https://linear.app/heph2/issue/HEP-23). Nessuna misura o successo fisico è stato inventato.
