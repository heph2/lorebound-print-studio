# Hardware: stato delle prove e calibrazione

**Nessuna compatibilità macchina è stata verificata fisicamente.** Le bozze contengono file di interscambio, non job direttamente pronti per Cameo 5 o Omni O1.

| Evidenza richiesta | Stato |
| --- | --- |
| PDF A4 Print & Cut esportato da Silhouette Studio con crocini reali | Non fornito |
| Versione/edizione Studio, impostazioni crocini, tappetino, orientamento | Non forniti |
| Scala/origine SVG verificata dentro Studio | Non misurata |
| Versione xTool Studio e importazione canali bianco/vernice | Non forniti / non verificati |
| Lettura sensore su foil, duplex e accuratezza taglio | Non misurati |

Il campo `verified` dei profili resta falso lato server. Non esiste un pulsante per dichiarare verificato un profilo manualmente. Export non-draft rifiutato, nessun crocino proprietario inventato. L’acquisizione e validazione del riferimento PDF è un incremento ancora da implementare (HEP-24), non una funzione simulata.

## Preparazione Silhouette Studio

1. Con la tua installazione reale crea una pagina A4 Print & Cut, marca modello Cameo 5, orientamento e tappetino esatti. Abilita i crocini nell’app. Esporta/stampa in PDF senza adattare la pagina.
2. Conserva PDF, hash, screenshot impostazioni e versione/edizione Studio. Misura posizioni, dimensioni ed esclusioni; non assumere che crocini SVG generici siano accettati dalla macchina.
3. Prova quante carte **a dimensione piena con bleed indipendente** entrano nelle regioni effettivamente utilizzabili. Nove carte 63×88 con bleed 1 mm occupano 195×270 mm, senza crocini né gap aggiuntivo; non è promessa di nove slot nel profilo reale.
4. Verifica se l’edizione importa SVG (può servire un’edizione a pagamento). Importa `cut.svg` nella stessa pagina/template e controlla dimensione fisica 210×297 mm e origine con misure. Il file contiene solo percorsi chiusi di taglio, non crocini o guide. Non tagliare il bordo pagina o i target di calibrazione.
5. Per la prova di scala usa un rettangolo pagina su un layer guida **non di taglio** dentro Studio. Se l’import sposta la geometria, conserva un template calibrato; non applicare offset non misurati. DXF non fornito perché non validato.

## Duplex e target

`calibration-front.svg` e `calibration-back.svg` contengono numeri, frecce e riferimenti asimmetrici nelle posizioni dei rispettivi slot. Sono **target di misura generici**, non crocini leggibili da una macchina, non file da tagliare.

- Ribaltamento lungo: `x_back = page_width - x_front - card_width`, Y invariata, prima degli offset lato. Artwork leggibile, non specchiato.
- Ribaltamento corto: stessa riflessione su Y. Controlla orientamento e verso di caricamento con i target asimmetrici prima di usare artwork reali.
- Stampa fronte, lascia asciugare/curare e verifica planarità, ribalta usando una dima e stampa il retro. Osserva contro luce e misura almeno gli angoli e il centro pagina.
- Registra offset fronte/retro solo da misure; eventuale correzione affine richiede più punti e non è implementata. Obiettivo iniziale ≤0,3 mm, non garantito.

Gli offset correnti sono traslazioni della geometria di posizionamento; il taglio usa le coordinate del fronte esportato. Se il workflow fisico richiede offset solo stampa indipendenti dal taglio, va calibrato e modellato esplicitamente prima della produzione.

## Foil, Omni e maschere

1. Verifica nella versione reale di xTool Studio se si possono importare e allineare canali bianco/vernice separati. Tutti i PNG hanno identico canvas, griglia e DPI; questo non dimostra che l’app li interpreti come canali di inchiostro.
2. Importa a dimensione fisica, non adattare alle dimensioni del contenuto. Conserva separati color/white/varnish; nero = nessuna copertura, bianco = piena copertura. Non convertire automaticamente la maschera in alpha senza una prova del formato accettato.
3. Se i canali indipendenti non sono supportati, registra una procedura manuale di composizione o un formato alternativo effettivamente verificato. Nessuna API proprietaria è presunta.
4. I crocini reali richiederanno una patch bianca opaca sotto il nero sul foil e nessuna vernice nell’area sensore. Le bozze attuali **non includono** questi crocini/patch. Esegui prove di lettura reale prima di produrre. Area opaca alternativa solo se passa test fisici.
5. Esegui provini di bianco, vernice e sovrapposizione su materiali reali. La simulazione UI non è prova colore, spessore o adesione.

## Registro da compilare durante i test fisici

Per ogni prova registra data, versione software, PDF/hash riferimento, profilo/versione, DPI, materiale, parametri cura, impostazioni macchina, orientamento/caricamento, misure X/Y ai quattro angoli e centro, successo/fallimento lettura sensore, scostamento taglio e foto. Non promuovere a produzione un profilo finché non passano import, sensore, duplex, maschere e taglio.

Tracciamento: [HEP-23](https://linear.app/heph2/issue/HEP-23). Nessuna misura o successo fisico è stato inventato.
