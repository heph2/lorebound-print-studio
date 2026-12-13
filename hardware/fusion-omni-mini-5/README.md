# Fusion Jig Omni Mini — carte pretagliate

Questo è il jig originale fornito dall’operatore in `Jig Piatto Piccolo.zip`, non la precedente cornice A4 rimovibile. STEP e 3MF sono conservati senza modifiche. Il portacarte ha un fondo: **non si solleva lasciando le carte sul tappetino**; rimane un supporto durante il processo, la cui compatibilità fisica deve essere verificata.

## Quote ricavate dallo STEP

| Elemento | Misura nominale |
| --- | --- |
| Inserto complessivo, due metà | 324 × 107,9 × 5 mm |
| Alloggiamenti | 5 in una fila |
| Ogni tasca | 63,3 × 88,3 mm |
| Passo fra tasche | 64,55 mm |
| Profondità della tasca | 0,7 mm |
| Carte previste | 63 × 88 mm |
| Spessore supporto dichiarato | 0,375 mm |

Il supporto dichiarato rimane nominalmente **0,325 mm sotto il bordo superiore**. Misurare il pezzo FDM e le carte effettive; verificare altezza di stampa, planarità e tenuta prima di avviare qualsiasi job. Non misurare soltanto la cornice e non impostare l’altezza basandosi sul solo spessore del foglio.

La cornice esterna misura circa 352,20×136,10 mm; gli elementi scendono fino a 14 mm dal piano superiore. Queste quote NON sono l’area stampabile: il [manuale O1](https://support.xtool.com/article/3084) dichiara 330×122 mm per il piatto Mini. L’inserto rientra geometricamente nell’area, ma montaggio della cornice e compatibilità della macchina non sono stati provati.

`Jig Omni.step` SHA-256: `aa0050b5ee58a089421d9373b57e571d80ea746be11a48e8d656272791ce1b7e`.

## Coordinate del profilo

LBS usa il profilo immutabile **`fusion-omni-mini-5-v1`**. Origine del canvas nell’angolo alto-sinistra dell’INSERTO, X verso destra e Y verso il basso. **TOP è il lato degli incavi circolari**, come in `assembly-top.png`; non implica che quel lato sia già stato identificato come fronte/retro della macchina.

Tasche da sinistra a destra, numeri UI 1–5:

| Tasca | X tasca | Y tasca | X carta | Y carta |
| --- | ---: | ---: | ---: | ---: |
| 1 | 1,25 | 13,6 | 1,25 | 13,9 |
| 2 | 65,8 | 13,6 | 65,8 | 13,9 |
| 3 | 130,35 | 13,6 | 130,35 | 13,9 |
| 4 | 194,9 | 13,6 | 194,9 | 13,9 |
| 5 | 259,45 | 13,6 | 259,45 | 13,9 |

Quote in mm. Ogni carta viene accostata a **SINISTRA e in BASSO**, non centrata nel gioco. L’origine inserto non è un’origine macchina calibrata: posizionare e calibrare il canvas completo in xTool Studio sul proprio montaggio. Non spostare o adattare indipendentemente i canali.

## Workflow in LBS

1. Importare illustrazioni e maschere, impostare quantità e retro eventuale.
2. In **Impostazioni → Flusso di lavoro**, scegliere **Pre-taglio → Fusion · Omni Mini · 5 carte**. Il formato diventa 324×107,9 mm, carta 63×88 mm e abbondanza iniziale zero. Restano modificabili abbondanza, raggio degli angoli, margine sicuro, DPI e impostazioni delle immagini. Il raggio si applica al pretaglio e a tutti i canali.
3. In **Caricamento / batch**, controllare tasche assegnate, carta/copia e corrispondenza con il foglio A4 di taglio. Nove carte richiedono un foglio di pretaglio e due caricamenti (5+4), non tre. L’ultimo caricamento lascia vuote le tasche non assegnate.
4. Generare lo ZIP. Si tratta di file di interscambio da calibrare, non di un job macchina nativo `.xs`/`.studio3` e non di una coda automatica inviata alle macchine.

CLI equivalente:

```sh
lbstudio --url http://localhost:8088 jigs
lbstudio --url http://localhost:8088 projects set PROJECT_ID --jig fusion-omni-mini-5-v1 --dpi 600
lbstudio --url http://localhost:8088 layout PROJECT_ID
lbstudio --url http://localhost:8088 export PROJECT_ID --output bundle-jig.zip
```

`--jig none` torna a un profilo A4 normale. Il server rifiuta dimensioni non corrispondenti al jig, crocini o offset che portano una carta fuori dalla propria tasca. L’abbondanza nonzero è ammessa solo se le impronte esterne di tutte e cinque le posizioni, fronte e retro, rimangono nel canvas senza sovrapporsi o intersecare esclusioni. Per la calibrazione globale usare prima il posizionamento XY dell’intero canvas in Studio, non grandi offset separati in LBS.

## Pretaglio Cameo

Lo ZIP contiene `precut/sheet-NNN.dxf` e `precut/sheet-NNN.svg`: descrivono **gli stessi tagli**, importarne uno solo per foglio.

- **DXF:** importabile anche in Silhouette Studio Basic; coordinate in millimetri, contorni chiusi, raccordi circolari esatti. Verificare che ogni sagoma misuri 63×88 mm dopo l’importazione.
- **SVG:** richiede Designer Edition o superiore. Pagina dichiarata A4 210×297 mm.
- Impostare A4, nessun crocino Print & Cut, nessun adattamento o ridimensionamento. Con nove carte la griglia misura 195×270 mm, con 3 mm fra le carte e origine nominale a 7,5×13,5 mm dal bordo alto-sinistra dell’A4. Se Studio ricentra l’importazione, verificare scala e margini prima del taglio; le sagome sono vuote, quindi non devono registrarsi con una stampa esistente.
- Solo i contorni delle carte sono entità di taglio: niente bordo pagina, guide o testi. Il foglio finale contiene soltanto le copie richieste.
- Regolare lama, forza e passate con un test sul supporto reale. La geometria del file non dimostra l’esito di taglio del materiale foil.

[Formati supportati nelle diverse edizioni di Silhouette Studio](https://silhouetteamerica.freshdesk.com/support/solutions/articles/35000282776-file-types-and-features).

## Caricamento e stampa O1

1. Usare `loading.csv` per associare ciascuna carta/copia alla tasca del caricamento. Nel CSV `slot` e `cut_slot` partono da **0**; UI e guida mostrano anche i numeri umani da **1**. `batch`, `cut_sheet` e `copy` partono da 1. Le posizioni di pretaglio sono ordinate per righe, dall’alto a sinistra.
2. Inserire le carte piatte, allineate a sinistra e in basso, TOP verso gli incavi. Verificare che rimangano ferme con il movimento del piatto; non improvvisare fissaggi sporgenti vicino alla testina. Non rimuovere le carte fra i tre canali dello stesso lato.
3. Misurare e verificare l’intera configurazione fisica. La cornice è più grande dell’area di lavorazione; non considerarla automaticamente compatibile solo perché l’inserto rientra nelle quote nominali.
4. Importare i PNG di `batch-NNN/` nello stesso template xTool Studio, con W/H **324×107,9 mm**, stesso X/Y e orientamento. Ogni file contiene già tutte le carte di quel caricamento. Non importare come livelli di produzione `proof.pdf`, `preview.jpg`, guide o target di calibrazione.
5. Calibrare un provino prima del lotto, verificando posizione agli estremi della fila. Conservare tutto il canvas anche se i bordi sono trasparenti. Disattivare crop, auto-fit e Smart Mask indipendenti. Salvare il template; Studio 1.11 documenta la sostituzione immagine che mantiene posizione, dimensioni e impostazioni.
6. Per foil visto dal lato stampato: `front-white.png` → **White Only**; `front-color.png` → **Color Only**; `front-varnish.png` → **Varnish Only**. Le maschere sono bianche su trasparente: alpha zero = niente inchiostro, opaco = massimo, alpha intermedio = copertura parziale. Non appiattirle su uno sfondo e non stamparle come immagini colore. Print by grayscale di Studio 1.11 è compatibile, ma la selettività è già nell’alpha; non aggiungere White+Color automatico al colore.
7. Configurare densità, numero di passate e cura in Studio, verificandoli su materiale reale. Se non serve il retro, non stampare i tre `back-*.png`, completamente trasparenti.
8. Per il retro, completare e verificare la cura del fronte, poi girare **ogni carta come una pagina di libro**, mantenendo il riferimento TOP in alto, e rimetterla nella STESSA tasca. Non girare l’intero jig: gli alloggiamenti non vengono riflessi sull’intera pagina. Provare il duplex prima della produzione e verificare che la superficie stampata non venga danneggiata dall’appoggio.
9. Terminato un caricamento, seguire la distinta del successivo. Il software prepara il bundle, ma caricamento, selezione del canale e avvio dei job restano manuali.

L’abbondanza parte da zero per evitare overspray intenzionale. Puoi aumentare **Abbondanza / spruzzo sul jig (mm)** in Impostazioni: lo strabordo sporca deliberatamente il jig e non sostituisce le verifiche di altezza, protezione e pulizia. Per sorgenti con bleed già presente, imposta **Rettangolo di taglio nella sorgente** e **Generazione abbondanza → Dalla cornice originale** mantenendo allineati i fotogrammi di colore/maschere ([manifest e procedura CTS](../../README.md#sorgenti-con-bleed-già-incluso-per-esempio-card-texture-studio)). LBS conserva il taglio 63×88 mm e non deforma un trim sorgente 63,5×88 mm. Nessuna impostazione elimina da sola gioco FDM, errore di taglio o registro: provare prima di produrre. Il raggio delle tasche non impone il raggio di taglio.

Fonti xTool: [stampa Flat](https://support.xtool.com/article/3736), [Studio 1.11, Print by grayscale e Image Replacement](https://support.xtool.com/article/4157). Nessuna verifica fisica di fit, precisione, adesione o cura è stata effettuata.

## File pronti e prova visiva

- [`precut-9up-r3.dxf`](precut-9up-r3.dxf) / [`precut-9up-r3.svg`](precut-9up-r3.svg): pretaglio fisso di nove carte 63×88 mm, raggio 3 mm. Importare un solo formato. Per un raggio o quantità diversi usare l’export del progetto.
- [`placement-guide.svg`](placement-guide.svg): guida del jig, **non da stampare o tagliare**.
- [`profile.json`](profile.json): quote e provenienza del profilo.
- [`loading-batch-2.webp`](loading-batch-2.webp): UI reale con quattro carte e quinta tasca vuota.

Il pacchetto di provino con nove illustrazioni geometriche è stato esportato dall’applicazione e salvato sulla workstation in `~/Downloads/Lorebound-Jig-Mini-5-prova.zip`. Non contiene le illustrazioni commerciali del proprio bundle: importarle nel progetto per generare i relativi PNG.

