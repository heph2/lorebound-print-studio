import type { Asset, Project } from '../lib/model';
import type { Labels, Locale } from '../lib/i18n';
import { text } from '../lib/i18n';
import { AssetPicker, Field, MM, Select } from './Controls';
import { registrationURL, useRegistrationProfiles } from '../lib/registration';
import { useJigProfiles } from '../lib/jig';
export type Edit = (mutate: (project: Project) => void) => void;
export type UploadAsset = (files: File[], assign: (project: Project, id: string) => void) => void;
export default function Settings({ project, assets, edit, uploadAsset, locale, labels }: { project: Project; assets: Asset[]; edit: Edit; uploadAsset: UploadAsset; locale: Locale; labels: Labels }) {
  const t = (it: string, en: string) => text(locale, it, en);
  const { profiles, loading, error } = useRegistrationProfiles();
  const jig = !!project.profile.jig;
  const { profiles: jigs, loading: jigLoading, error: jigError } = useJigProfiles();
  const selectWorkflow = (id: string) => {
    const reference = jigs.find(value => value.id === id);
    if (id && !reference) return;
    edit(p => {
      p.profile.jig = id; p.profile.registration = ''; p.profile.verified = false;
      p.profile.id = id || 'a4-draft';
      p.profile.name = reference ? reference.name : 'A4 draft';
      p.profile.version = reference ? reference.version : 1;
      p.profile.page_width = reference ? reference.page_width : 210000;
      p.profile.page_height = reference ? reference.page_height : 297000;
      p.profile.margin = reference ? 0 : 5000; p.profile.gap = reference ? 0 : 3000;
      p.profile.exclusions = []; p.front_offset = { x: 0, y: 0 }; p.back_offset = { x: 0, y: 0 };
      if (reference) {
        p.geometry.width = reference.card_width; p.geometry.height = reference.card_height; p.geometry.bleed = 0;
        const half = Math.min(reference.card_width, reference.card_height) / 2;
        p.geometry.radius = Math.min(p.geometry.radius, half);
        p.geometry.safe = Math.min(p.geometry.safe, half - 1);
      }
    });
  };
  const registrationID = project.profile.registration || '';
  const registration = profiles.find(profile => profile.id === registrationID);
  const selectRegistration = (id: string) => {
    const reference = profiles.find(profile => profile.id === id);
    if (id && !reference) return;
    edit(p => {
      p.profile.registration = id;
      if (reference) {
        p.profile.name = reference.name;
        p.profile.page_width = reference.page_width;
        p.profile.page_height = reference.page_height;
      }
    });
  };
  return <div className="settings-grid">
    <section className="panel"><div className="section-heading"><span className="eyebrow">01 / {t('PROGETTO', 'PROJECT')}</span><h2>{t('Identità e formato', 'Identity & format')}</h2></div><Field label={labels.name} value={project.name} onCommit={value => edit(p => { p.name = value; })} /><div className="form-grid">{(['width', 'height', 'radius', 'bleed', 'safe'] as const).filter(key => !jig || (key !== 'width' && key !== 'height')).map((key) => <MM key={key} label={{ width: t('Larghezza carta', 'Card width'), height: t('Altezza carta', 'Card height'), radius: t('Raggio angoli', 'Corner radius'), bleed: jig ? t('Abbondanza / spruzzo sul jig', 'Bleed / jig overspray') : t('Abbondanza', 'Bleed'), safe: t('Margine sicuro', 'Safe inset') }[key]} value={project.geometry[key]} min={key === 'width' || key === 'height' ? 1 : 0} onChange={value => edit(p => { p.geometry[key] = value; })} />)}<Field label={t('Risoluzione (DPI)', 'Resolution (DPI)')} value={project.dpi} type="number" min={72} max={1200} onCommit={value => edit(p => { p.dpi = Number(value); })} /></div><p className="fine-print">{t('DPI personalizzati da 72 a 1200; salva con Invio o uscendo dal campo. Il taglio mantiene le dimensioni originali e l’abbondanza è esterna. Aumentare i DPI non aggiunge dettagli mancanti agli originali.', 'Custom DPI from 72 to 1200; save with Enter or by leaving the field. Cut dimensions stay unchanged and bleed lies outside the cut. Increasing DPI cannot add detail missing from the originals.')}</p><p className="fine-print">{t('Canvas di esportazione', 'Export canvas')}: {Math.round(project.profile.page_width * project.dpi / 25400)} × {Math.round(project.profile.page_height * project.dpi / 25400)} px · {t('limite 150 MP per foglio; più DPI richiedono più memoria e tempo.', '150 MP per sheet limit; higher DPI require more memory and time.')}</p></section>
    <section className="panel">
      <div className="section-heading"><span className="eyebrow">02 / {t('FOGLIO', 'SHEET')}</span><h2>{t('Profilo e area utile', 'Profile & usable area')}</h2></div>
      <Select label={t('Flusso di lavoro', 'Workflow')} value={project.profile.jig || ''} onChange={selectWorkflow}>
        <option value="">{t('Foglio intero normale', 'Normal full sheet')}</option>
        {project.profile.jig && !jigs.some(value => value.id === project.profile.jig) && <option value={project.profile.jig}>{project.profile.jig}</option>}
        {jigs.map(value => <option key={value.id} value={value.id}>{t('Pre-taglio →', 'Pre-cut →')} {value.name}</option>)}
      </Select>
      {jigLoading && <p role="status">{t('Caricamento dime…', 'Loading jigs…')}</p>}
      {jigError && <p role="alert">{jigError}</p>}
      {jig && <div className="notice warning"><strong>Fusion Jig Omni Mini · 5 {t('tasche', 'pockets')}</strong><p>{t('Taglio fisso 63 × 88 mm. Canvas fisso 324 × 107,9 mm. TOP = lato con incavi circolari; appoggia ogni carta a SINISTRA e in BASSO nella tasca.', 'Fixed 63 × 88 mm cut. Fixed 324 × 107.9 mm canvas. TOP = circular finger-notch side; seat each card against the LEFT and BOTTOM of its pocket.')}</p><p>{t('La selezione del jig imposta abbondanza zero. Puoi aumentarla esplicitamente: lo spruzzo fuori carta sporca il jig. Il server rifiuta ingombri fuori canvas, sovrapposti o nelle esclusioni, su entrambi i lati; questi controlli geometrici non verificano la distanza fisica dalla testina.', 'Selecting the jig sets zero bleed. You may explicitly increase it: overspray beyond the card soils the jig. The server rejects footprints outside the canvas, overlapping each other or intersecting exclusions, on both sides; these geometric checks do not verify physical head clearance.')}</p><p>{t('Incasso 0,7 mm; cartoncino 0,375 mm; inserto 5 mm. Altezza reale e compatibilità hardware non verificate: misurare prima di stampare.', 'Recess 0.7 mm; stock 0.375 mm; insert 5 mm. Actual height and hardware fit are unverified: measure before printing.')}</p></div>}
      {!jig && <>
      <Select label={t('Registrazione', 'Registration')} value={registrationID} onChange={selectRegistration}>
        <option value="">{t('Nessuna · senza crocini', 'None · no marks')}</option>
        {registrationID && !registration && <option value={registrationID}>{registrationID} · {t('non disponibile', 'unavailable')}</option>}
        {profiles.map(profile => <option key={profile.id} value={profile.id}>{profile.name} · {profile.source_filename} · {t('hardware non verificato', 'hardware unverified')}</option>)}
      </Select>
      {loading && <p className="fine-print" role="status">{t('Caricamento riferimenti…', 'Loading references…')}</p>}
      {error && <p className="fine-print" role="alert">{t('Riferimenti non disponibili', 'References unavailable')}: {error}</p>}
      {registrationID && !registration && !loading && !error && <p className="fine-print" role="alert">{t('Riferimento sconosciuto: seleziona un riferimento disponibile oppure nessuno.', 'Unknown reference: select an available reference or none.')}</p>}
      {registration && <>
        <div className="row"><a href={registrationURL(registration.id, 'reference.pdf')} target="_blank" rel="noreferrer">{t('Apri PDF originale', 'View original PDF')}</a><a href={registrationURL(registration.id, 'reference.pdf')} download={registration.source_filename}>{t('Scarica PDF', 'Download PDF')}</a></div>
        <p className="fine-print">{t('Il file si chiama cameo-a5-marks.pdf, ma la pagina è A4 (210,016 × 297,011 mm). Ritagli raster originali conservati, non crocini ridisegnati.', 'The filename is cameo-a5-marks.pdf, but the page is A4 (210.016 × 297.011 mm). Original raster crops are preserved; marks are not redrawn.')}</p>
        <p className="fine-print">{t('Solo FRONTE: colore dai ritagli originali, fondo bianco opaco su ogni intera toppa, nessuna vernice. Posizioni fisse su ogni foglio, indipendenti dagli offset. Esclusioni personalizzate e correzioni restano separate.', 'FRONT ONLY: original crop colors, opaque white underbase across each full patch, no varnish. Fixed positions on every sheet, independent of offsets. Custom exclusions and offsets remain separate.')}</p>
        <p className="fine-print">{t('Taglio fisico e zone tratteggiate di esclusione di Silhouette Studio non verificati. Non vengono aggiunte zone Studio presunte.', 'Physical cutting and Silhouette Studio hatched exclusion zones are unverified. No assumed Studio zones are added.')}</p>
      </>}
      </>}
      {!jig && <Field label={t('Nome profilo', 'Profile name')} value={project.profile.name} onCommit={value => edit(p => { p.profile.name = value; })} />}
      {registrationID && <p className="fine-print">{t('Formato fisso del riferimento', 'Fixed reference size')}: {(project.profile.page_width / 1000).toLocaleString(locale, { minimumFractionDigits: 3 })} × {(project.profile.page_height / 1000).toLocaleString(locale, { minimumFractionDigits: 3 })} mm</p>}
      <div className="form-grid">
        {!jig && <Field label={t('Versione profilo', 'Profile version')} value={project.profile.version} type="number" min={1} onCommit={value => edit(p => { p.profile.version = Number(value); })} />}
        {!jig && !registrationID && (['page_width', 'page_height'] as const).map((key, index) => <MM key={key} label={[t('Larghezza foglio', 'Sheet width'), t('Altezza foglio', 'Sheet height')][index]} value={project.profile[key]} min={1} onChange={value => edit(p => { p.profile[key] = value; })} />)}
        {!jig && (['margin', 'gap'] as const).map((key, index) => <MM key={key} label={[t('Margine uniforme', 'Uniform margin'), t('Spazio aggiuntivo', 'Additional gap')][index]} value={project.profile[key]} min={0} onChange={value => edit(p => { p.profile[key] = value; })} />)}
      </div>
      {!jig && <p className="fine-print">{registrationID ? t('Le toppe del riferimento sono riservate automaticamente. Le esclusioni personalizzate riducono ulteriormente lo spazio senza ridimensionare le carte.', 'Reference patches are reserved automatically. Custom exclusions further reduce usable space without resizing cards.') : t('Nessun crocino aggiunto. Le esclusioni riducono lo spazio disponibile senza ridimensionare le carte.', 'No marks are added. Exclusions reduce usable space without resizing cards.')}</p>}
    </section>
    <section className="panel"><div className="section-heading"><span className="eyebrow">03 / DUPLEX</span><h2>{t('Ribaltamento e correzioni', 'Flip & offsets')}</h2></div>{!jig && <Select label={t('Asse di ribaltamento', 'Flip axis')} value={project.flip} onChange={value => edit(p => { p.flip = value; })}><option value="long">{t('Bordo lungo · asse verticale', 'Long edge · vertical axis')}</option><option value="short">{t('Bordo corto · asse orizzontale', 'Short edge · horizontal axis')}</option></Select>}<div className="form-grid">{(['front_offset', 'back_offset'] as const).flatMap(side => (['x', 'y'] as const).map(axis => <MM key={side + axis} signed label={(side === 'front_offset' ? labels.front : labels.back) + ' · ' + axis.toUpperCase()} value={project[side][axis]} onChange={value => edit(p => { p[side][axis] = value; })} />))}</div>{jig && <p className="fine-print">{t('Gira ogni carta singolarmente nella stessa tasca, non l’intera dima. Calibra XY in xTool Studio sul canvas completo (origine in alto a sinistra), non come origine macchina. Offset fuori tasca o pagina vengono rifiutati.', 'Flip each card individually in the same pocket, not the whole jig. Calibrate XY in xTool Studio against the full canvas (top-left origin), not a machine origin. Offsets outside a pocket or page are rejected.')}</p>}<p className="fine-print">{t('Le illustrazioni restano leggibili, non specchiate. Verifica fisicamente il ribaltamento e misura gli scostamenti prima della stampa.', 'Artwork stays readable, not mirrored. Physically verify the flip and measure offsets before printing.')}</p></section>
    <section className="panel"><div className="section-heading"><span className="eyebrow">04 / {t('LIBRERIA', 'LIBRARY')}</span><h2>{t('Retro predefinito', 'Default back')}</h2></div><AssetPicker label={t('Retro condiviso dal progetto', 'Project-wide default back')} value={project.default_back} assets={assets} locale={locale} labels={labels} onChange={value => edit(p => { p.default_back = value; })} onUpload={files => uploadAsset(files, (p, id) => { p.default_back = id; })} /><p className="fine-print">{t('Usato quando una carta non ha un’illustrazione retro specifica. Le maschere restano indipendenti per ogni lato.', 'Used when a card has no back artwork override. Masks stay independent for each side.')}</p></section>
    {!jig && <section className="panel wide"><div className="row between"><div className="section-heading"><span className="eyebrow">05 / {t('ESCLUSIONI', 'EXCLUSIONS')}</span><h2>{t('Zone da lasciare libere', 'Keep-out regions')}</h2></div><button onClick={() => edit(p => { p.profile.exclusions = [...(p.profile.exclusions || []), { x: 0, y: 0, width: 10000, height: 10000 }]; })}>＋ {t('Aggiungi rettangolo', 'Add rectangle')}</button></div>{!(project.profile.exclusions || []).length && <p className="muted">{t('Nessuna zona di esclusione definita.', 'No exclusion regions defined.')}</p>}{(project.profile.exclusions || []).map((rect, index) => <div className="exclusion-row" key={index}><span className="index-badge">{index + 1}</span>{(['x', 'y', 'width', 'height'] as const).map(key => <MM key={key} label={{ x: 'X', y: 'Y', width: t('Larghezza', 'Width'), height: t('Altezza', 'Height') }[key]} value={rect[key]} min={key === 'width' || key === 'height' ? 0.001 : 0} onChange={value => edit(p => { p.profile.exclusions[index][key] = value; })} />)}<button className="text-button danger" aria-label={labels.remove + ' ' + (index + 1)} onClick={() => edit(p => { p.profile.exclusions.splice(index, 1); })}>{labels.remove}</button></div>)}</section>}
    <section className="panel wide"><div className="section-heading"><span className="eyebrow">06 / {t('CALIBRAZIONE', 'CALIBRATION')}</span><h2>{labels.reference}</h2></div><div className="notice warning"><strong>{labels.hardware}</strong><p>{registrationID ? t('Il PDF selezionato fornisce i crocini, non una certificazione: taglio fisico e zone tratteggiate di Silhouette Studio restano non verificati. Le esportazioni sono bozze da calibrare.', 'The selected PDF supplies marks, not certification: physical cutting and Silhouette Studio hatched zones remain unverified. Exports are drafts requiring calibration.') : t('Il riferimento e le note non certificano la compatibilità. Nessun crocino viene aggiunto finché non selezioni un riferimento PDF.', 'A reference and notes do not certify compatibility. No marks are added unless you select a PDF reference.')}</p></div><AssetPicker label={t('Immagine di riferimento', 'Reference image')} value={project.profile.reference_asset} assets={assets} locale={locale} labels={labels} onChange={value => edit(p => { p.profile.reference_asset = value; })} onUpload={files => uploadAsset(files, (p, id) => { p.profile.reference_asset = id; })} /><Field label={t('Note, impostazioni macchina e misurazioni', 'Notes, machine settings & measurements')} value={project.profile.notes} multiline onCommit={value => edit(p => { p.profile.notes = value; })} /></section>
  </div>;
}
