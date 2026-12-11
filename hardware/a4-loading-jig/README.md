# Dima rimovibile A4 per caricamento xTool O1

Guida per fogli **fisici nominali 210×297 mm**, sul piatto standard con tappetino adesivo. Supporto dichiarato dall’operatore: **0,375 mm**. Non è una dima per carte già ritagliate, un accessorio BatchFlow o un fissaggio certificato xTool.

**Solo caricamento: togliere completamente la dima prima di scansione, misura altezza, movimento della testina e stampa.** Il foglio rimane sul tappetino. Non lasciare cornice, piastrine o riferimenti mobili nell’area macchina. Nessuna prova fisica di ingombro, adesione, precisione o stampa è stata eseguita.

## File

- `a4-loading-jig.sc`: progetto parametrico SolidCraft, in posizione assemblata.
- `a4-loading-jig.step`: assieme geometrico per altri CAD; non è il file da mandare intero allo slicer.
- `corner-a.stl`: stampare **2 copie**, per basso-sinistra e alto-destra; la seconda ruotata di 180° nel piano.
- `corner-b.stl`: stampare **2 copie**, per basso-destra e alto-sinistra; la seconda ruotata di 180° nel piano.
- `splice.stl`: stampare **4 copie**, piastrine da incollare sopra le giunzioni.
- `assembly.png`: vista dell’assieme.

Gli STL sono in millimetri, con la faccia inferiore a Z=0 e coordinate XY locali. Importare come oggetti separati, scala **100%**, senza adattamento automatico al piatto. Non specchiare gli angoli: A e B sono già due geometrie distinte.

## Quote nominali del CAD

| Elemento | Dimensioni in mm |
| --- | --- |
| Apertura interna | 210,8 × 297,8 |
| Ingombro esterno assemblato | 234,8 × 321,8 |
| Ogni angolo A/B | 117,4 × 160,9 × 3 |
| Ogni piastrina | 32 × 12 × 2 |
| Larghezza delle aste | 12 |
| Altezza massima assemblata, senza colla | 5 |

Ogni pezzo entra nel volume della A1 Mini e nel limite 256×256 indicato per la H2D. La cornice assemblata non entra in quei piatti FDM: va assemblata dopo la stampa.

Il gioco **0,8 mm è totale per asse**, non per lato. Accostando il foglio a sinistra e in basso, rimane sul lato destro e su quello alto. Non centrare il foglio nell’apertura. Il riferimento pagina è l’angolo interno basso-sinistra `(0,0)`, X verso destra, Y verso l’alto, vista dall’alto. Segnare esternamente quell’angolo dopo l’assemblaggio, senza creare rilievi sul fondo.

Il formato digitale del PDF Cameo (210,016×297,011 mm) non è la misura del cartoncino. La dima usa A4 nominale; gli artwork vanno invece importati alla dimensione del manifest, senza riscalarli per occupare l’apertura della dima.

## Stampa FDM

Punto di partenza, da verificare sulla propria macchina:

- PLA, ugello 0,4 mm, layer 0,2 mm, quattro pareti, quattro strati superiori/inferiori, infill 25%.
- Pezzi piatti sul piatto, nessun supporto. Stampare separatamente almeno un A e un B per controllare scala e planarità prima di completare il set.
- Un brim esterno da 3–5 mm è opzionale se gli angoli si sollevano; non deve restare sul pezzo finito.
- Rimuovere bave ed elephant foot sul bordo interno: a 0,375 mm il foglio deve toccare la parete verticale, non una bava del primo layer.
- Controllare le lunghezze con righello/calibro. Non compensare errori dimensionali FDM ridimensionando gli artwork.

## Assemblaggio fuori dalla macchina

1. Su una superficie piana protetta con materiale distaccante, disporre i quattro angoli come nell’assieme CAD: A in basso-sinistra/alto-destra, B negli altri due angoli. I bracci corti sono orizzontali, quelli lunghi verticali. Tutte le facce inferiori devono appoggiare sullo stesso piano.
2. Accostare le teste delle aste senza interstizi. Controllare apertura, parallelismo e squadro: diagonali interne nominali uguali, circa **364,858 mm**. Usare squadra e misure, non il foglio flessibile come unico riferimento.
3. Incollare ciascuna piastrina **sopra** una giunzione, centrata su di essa: 16 mm di sovrapposizione per ciascun lato. Le piastrine non devono sporgere nell’apertura. Usare adesivo compatibile con il materiale FDM, completamente indurito prima dell’uso.
4. Mantenere in squadra e in piano durante la cura. Togliere tutta la colla dal fondo e dai bordi interni; nessuna vite, nut o giunzione deve sporgere sotto il piano di appoggio.
5. Ricontrollare quote e planarità dopo la cura. Provare un foglio reale, premuto contro sinistra e basso: deve restare piatto, senza piegarsi e senza incastrarsi durante il sollevamento verticale della cornice.

Le giunzioni incollate non sono un sistema di smontaggio rapido. Sollevare la cornice con entrambe le mani; non torcerla. Il progetto non quantifica la resistenza delle giunzioni.

## Posizionamento sul tappetino e stampa

La dima non include fori, agganci o battute verso il piatto O1: non sono disponibili le sue quote meccaniche. Da sola **non conserva automaticamente le coordinate macchina** tra caricamenti.

1. Verificare fisicamente che la cornice trovi posto sul piatto standard senza interferenze durante il solo caricamento. L’area di lavorazione standard dichiarata è 330×420 mm; non rappresenta le dimensioni meccaniche del piatto. Il piatto mini, area 330×122 mm, non è adatto a questo foglio.
2. Evitare che la cornice si incolli al tappetino: proteggere soltanto l’area sotto le aste con materiale distaccante sottile e rimovibile, senza coprire l’adesivo sotto il foglio. Verificare che non si generino inclinazioni o spostamenti della guida. Nessuna pellicola o labbro deve passare sotto il supporto.
3. Scegliere una posizione ripetibile, registrare distanza e orientamento rispetto a riferimenti fissi realmente misurati sul proprio piatto, e segnare riferimenti esterni compatibili con le istruzioni xTool. Non usare come battuta la testina o altre parti mobili. Verificare il riposizionamento con un provino prima di ogni lotto.
4. Appoggiare il foglio direttamente sul tappetino adesivo, accostarlo delicatamente alle pareti sinistra e inferiore, quindi fissarlo uniformemente senza incurvarlo. Non usare la cornice per comprimere il foglio sui quattro lati.
5. Sollevare verticalmente la cornice afferrando le aste dall’esterno, senza trascinare il foglio. Verificare che il foglio non si sia mosso. Togliere guida e qualsiasi accessorio mobile dalla macchina.
6. Solo ora eseguire scansione/misura altezza secondo il manuale O1. Il materiale da misurare è il foglio reale, non la cornice da 3–5 mm. Non fissare manualmente l’altezza usando questo modello.
7. In xTool Studio importare i PNG full-page dello stesso lato con **identici W/H e X/Y**, alla dimensione del manifest. Nessun crop, auto-fit o Smart Mask indipendente per canale. Calibrare una volta l’origine pagina contro il foglio posizionato, poi mantenerla comune ai tre canali.
8. Per un provino foil visto dal lato stampato: bianco selettivo (White Only + Print by grayscale), colore (Color Only), poi vernice selettiva (Varnish Only + Print by grayscale). Non spostare né staccare il foglio fra i job; densità e numero di passate si regolano e si provano nella versione reale di Studio.
9. Verificare sovrapposizione su un provino agli angoli e al centro prima degli artwork. La dima non corregge deformazioni del supporto, importazione software o deriva della macchina. Il retro richiede una calibrazione duplex distinta.

Smart Mask non è il riferimento di registro di questa dima. La compatibilità fra foil, adesivo, inchiostri e cura deve essere provata sul materiale reale. Seguire le istruzioni di sicurezza del produttore.

## Modificare le dimensioni

Aprire il `.sc` in SolidCraft e modificare i parametri `sheet_w`, `sheet_h`, `clearance`, `rail`, `frame_t`, `splice_l`, `splice_t`. Coordinate delle aste e piastrine seguono questi parametri. Il foglio non è incluso come corpo solido: il centro deve rimanere vuoto.

Dopo ogni modifica ricontrollare apertura, ingombri, sovrapposizioni delle piastrine e limite del piatto FDM, quindi riesportare i pezzi. Il parametro `clearance` non rappresenta una precisione garantita. Per stock fuori misura, misurare prima il lotto e scegliere il gioco; non forzare il foglio.

## Verifica digitale e limiti

Verificati con SolidCraft: otto corpi chiusi, nessun errore di timeline, volumi nominali di 9586,8 mm³ per angolo e 768 mm³ per piastrina, totale 41419,2 mm³. Provata variazione parametrica `sheet_w` da 210 a 212 mm e ritorno: aperture, corpi e giunzioni seguono la quota, senza errori.

Verifica digitale non equivale a prova fisica. Rimangono da misurare: dimensioni FDM, squadro dopo incollaggio, distacco dal tappetino, ripetibilità di caricamento, sovrapposizione dei canali, adesione/cura sul foil e successivo taglio Cameo. Nessuna tolleranza di produzione è certificata.

Fonti: [manuale O1 e aree dei piatti](https://support.xtool.com/article/3084), [Flat Print](https://support.xtool.com/article/3736), [Print by grayscale in Studio 1.11](https://support.xtool.com/article/4157). [Workflow hardware del progetto](../../docs/hardware.md).
