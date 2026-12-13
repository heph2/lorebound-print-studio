import { useCallback, useEffect, useRef, useState } from 'react';
import { useSound } from '@bruceblay/materia-ui';
import type { Asset, Card, Finding, ImportResult, Job, LayerKey, LayoutResult, Project, SideKey } from '../lib/model';
import { clone, previewURL, projectURL, terminal } from '../lib/model';
import { APIError, api, errorMessage, multipart } from '../lib/api';
import { labels as dictionaries, text, type Locale } from '../lib/i18n';
import { Upload } from './Controls';
import Preview from './Preview';
import Settings, { type Edit, type UploadAsset } from './Settings';
import CardEditor from './CardEditor';
import Machines from './Machines';
import MateriaExperience, { MateriaPreferences } from './MateriaExperience';

type Tab = 'projects' | 'import' | 'cards' | 'sheets' | 'preflight' | 'export' | 'settings' | 'machines';
const tabs: Tab[] = ['projects', 'import', 'cards', 'sheets', 'preflight', 'export', 'settings', 'machines'];
const symbols: Record<Tab, string> = { projects: 'command', import: 'support', cards: 'magic', sheets: 'independent', preflight: 'support', export: 'summon', settings: 'command', machines: 'independent' };
const remember = (key: string, value: string) => { try { localStorage.setItem('lorebound.' + key, value); } catch { /* Browser storage is optional; the server remains authoritative. */ } };
const recalled = (key: string) => { try { return localStorage.getItem('lorebound.' + key) || ''; } catch { return ''; } };

export default function Studio() {
  return <MateriaExperience><StudioWorkspace /></MateriaExperience>;
}

function StudioWorkspace() {
  const { play } = useSound();
  const [locale, setLocale] = useState<Locale>(() => recalled('locale') === 'en' ? 'en' : 'it');
  const t = (it: string, en: string) => text(locale, it, en);
  const [tab, setTab] = useState<Tab>('projects');
  const [projects, setProjects] = useState<Project[]>([]); const [assets, setAssets] = useState<Asset[]>([]);
  const [project, setProject] = useState<Project | null>(null); const projectRef = useRef<Project | null>(null);
  const labels = project?.profile.jig ? { ...dictionaries[locale], sheets: t('Caricamenti', 'Batches') } : dictionaries[locale];
  const [saving, setBusy] = useState(false); const busyRef = useRef(false); const [initializing, setInitializing] = useState(true);
  const [cutting, setCutting] = useState(false); const cuttingRef = useRef(false);
  const busy = saving || cutting;
  const machineBusy = useCallback((value: boolean) => { cuttingRef.current = value; setCutting(value); }, []);
  const [error, setError] = useState(''); const [conflict, setConflict] = useState(false); const [warnings, setWarnings] = useState<string[]>([]);
  const [layout, setLayout] = useState<LayoutResult | null>(null); const [findings, setFindings] = useState<Finding[]>([]); const [analysisError, setAnalysisError] = useState(''); const [analyzing, setAnalyzing] = useState(false);
  const [selected, setSelected] = useState<string[]>([]); const [active, setActive] = useState(''); const [side, setSide] = useState<SideKey>('front'); const [layer, setLayer] = useState<LayerKey>('artwork'); const [page, setPage] = useState(0);
  const [guides, setGuides] = useState(true); const [dragging, setDragging] = useState(false); const [newName, setNewName] = useState('');
  const undoStack = useRef<Project[]>([]); const redoStack = useRef<Project[]>([]); const [historyVersion, setHistoryVersion] = useState(0);
  const [job, setJob] = useState<Job | null>(null); const [streamError, setStreamError] = useState('');
  const previousJob = useRef<{ id: string; status: string } | null>(null);
  useEffect(() => {
    const previous = previousJob.current;
    if (job && previous?.id === job.id && !['completed', 'failed', 'cancelled'].includes(previous.status) && terminal(job)) {
      play(job.status === 'completed' ? 'save' : job.status === 'failed' ? 'error' : 'cancel');
    }
    previousJob.current = job ? { id: job.id, status: job.status } : null;
  }, [job?.id, job?.status, play]);
  useEffect(() => { document.documentElement.lang = locale; remember('locale', locale); }, [locale]);
  const clearHistory = () => { undoStack.current = []; redoStack.current = []; setHistoryVersion(value => value + 1); };
  const accept = useCallback((value: Project) => {
    projectRef.current = value; setProject(value); remember('project', value.id);
    setProjects(current => [value, ...current.filter(item => item.id !== value.id)]);
    setSelected(current => current.filter(id => value.cards.some(card => card.id === id)));
    setActive(current => value.cards.some(card => card.id === current) ? current : value.cards[0]?.id || '');
  }, []);
  const run = async (action: () => Promise<void>) => {
    if (busyRef.current || cuttingRef.current) return;
    busyRef.current = true; setBusy(true); setError(''); setConflict(false);
    try { await action(); } catch (caught) { setError(errorMessage(caught)); setConflict(caught instanceof APIError && caught.status === 409); play('error'); }
    finally { busyRef.current = false; setBusy(false); }
  };
  const load = () => run(async () => {
    try {
      const [list, library] = await Promise.all([api<Project[]>('/api/projects'), api<Asset[]>('/api/assets')]);
      setProjects(list || []); setAssets(library || []);
      const last = recalled('project'); const existing = (list || []).find(item => item.id === last && !item.archived);
      if (existing) { accept(await api<Project>(projectURL(existing.id))); clearHistory(); }
      const jobID = recalled('job');
      if (jobID) { try { setJob(await api<Job>('/api/jobs/' + encodeURIComponent(jobID))); } catch { remember('job', ''); } }
    } finally { setInitializing(false); }
  });
  useEffect(() => { load(); }, []);
  useEffect(() => {
    if (!project) { setLayout(null); setFindings([]); return; }
    const controller = new AbortController(); setAnalyzing(true); setAnalysisError(''); setLayout(null); setFindings([]);
    Promise.allSettled([api<LayoutResult>('/api/layout', { method: 'POST', body: JSON.stringify(project), signal: controller.signal }), api<Finding[]>('/api/preflight', { method: 'POST', body: JSON.stringify(project), signal: controller.signal })])
      .then(([result, checks]) => {
        if (controller.signal.aborted) return;
        const failures: string[] = [];
        if (result.status === 'fulfilled') {
          setLayout(result.value);
          setPage(value => Math.min(value, Math.max(0, result.value.sheets.length - 1)));
        } else failures.push(errorMessage(result.reason));
        if (checks.status === 'fulfilled') setFindings(checks.value || []);
        else failures.push(errorMessage(checks.reason));
        setAnalysisError(failures.join(' · '));
      })
      .finally(() => { if (!controller.signal.aborted) setAnalyzing(false); });
    return () => controller.abort();
  }, [project]);
  useEffect(() => {
    if (!job || terminal(job)) return;
    const source = new EventSource('/api/jobs/' + encodeURIComponent(job.id) + '/events'); let disposed = false;
    source.onmessage = event => {
      try { const next = JSON.parse(event.data) as Job; setJob(next); setStreamError(''); if (terminal(next)) source.close(); }
      catch { setStreamError(t('Evento non leggibile. Riconnessione automatica.', 'Unreadable event. Reconnecting automatically.')); }
    };
    source.onerror = () => {
      setStreamError(t('Connessione agli eventi interrotta. Riconnessione automatica…', 'Event connection interrupted. Reconnecting automatically…'));
      api<Job>('/api/jobs/' + encodeURIComponent(job.id)).then(next => { if (!disposed) { setJob(next); if (terminal(next)) { source.close(); setStreamError(''); } } }).catch(() => { /* EventSource reconnects without starting another export. */ });
    };
    return () => { disposed = true; source.close(); };
  }, [job?.id, locale]);
  const pushHistory = (previous: Project) => { undoStack.current = [...undoStack.current.slice(-49), clone(previous)]; redoStack.current = []; setHistoryVersion(value => value + 1); };
  const save = async (next: Project, track = true) => {
    const previous = projectRef.current; if (!previous) return;
    const saved = await api<Project>(projectURL(previous.id), { method: 'PATCH', body: JSON.stringify({ ...next, id: previous.id, revision: previous.revision }) });
    if (track) pushHistory(previous); accept(saved); play('save');
  };
  const edit: Edit = mutate => { void run(async () => { if (!projectRef.current) return; const next = clone(projectRef.current); mutate(next); await save(next); }); };
  const uploadAsset: UploadAsset = (files, assign) => { void run(async () => {
    const uploaded = await api<Asset[]>('/api/assets', { method: 'POST', body: multipart(files) });
    if (!uploaded.length || !projectRef.current) return;
    setAssets(current => [...uploaded, ...current.filter(item => !uploaded.some(value => value.id === item.id))]);
    const next = clone(projectRef.current); assign(next, uploaded[0].id); await save(next);
  }); };
  const history = (redo: boolean) => { void run(async () => {
    const from = redo ? redoStack.current : undoStack.current; const to = redo ? undoStack.current : redoStack.current;
    const previous = projectRef.current; const next = from[from.length - 1]; if (!previous || !next) return;
    await save(clone(next), false); from.pop(); to.push(clone(previous)); setHistoryVersion(value => value + 1);
  }); };
  const openProject = (id: string) => { void run(async () => { accept(await api<Project>(projectURL(id))); clearHistory(); setWarnings([]); setTab('cards'); setSelected([]); setPage(0); }); };
  const createProject = (sample = false) => { void run(async () => {
    let value = await api<Project>('/api/projects', { method: 'POST', body: JSON.stringify({ name: newName.trim() || labels.newProject }) });
    accept(value); clearHistory(); setNewName(''); setWarnings([]); setTab('import');
    if (sample) { value = await api<Project>(projectURL(value.id) + '/sample?revision=' + value.revision, { method: 'POST' }); accept(value); setAssets(await api<Asset[]>('/api/assets')); setTab('cards'); }
  }); };
  const loadSample = () => { void run(async () => { const previous = projectRef.current; if (!previous) return;
    const value = await api<Project>(projectURL(previous.id) + '/sample?revision=' + previous.revision, { method: 'POST' }); pushHistory(previous); accept(value); setAssets(await api<Asset[]>('/api/assets')); setTab('cards');
  }); };
  const importFiles = (files: File[]) => { if (!files.length) return; void run(async () => {
    const previous = projectRef.current; if (!previous) return;
    const result = await api<ImportResult>(projectURL(previous.id) + '/imports?revision=' + previous.revision, { method: 'POST', body: multipart(files) });
    pushHistory(previous); accept(result.project); setAssets(current => [...result.assets, ...current.filter(item => !result.assets.some(value => value.id === item.id))]);
    setWarnings(result.warnings || []); setTab('cards');
  }); };
  const restore = (files: File[]) => { void run(async () => { const value = await api<Project>('/api/restore', { method: 'POST', body: multipart(files) }); accept(value); clearHistory(); setAssets(await api<Asset[]>('/api/assets')); setWarnings([]); setTab('cards'); }); };
  const startExport = () => { void run(async () => { const current = projectRef.current; if (!current) return;
    const next = await api<Job>('/api/exports', { method: 'POST', body: JSON.stringify({ project_id: current.id, revision: current.revision, draft: true }) }); setJob(next); remember('job', next.id); setStreamError('');
  }); };
  const card = project?.cards.find(value => value.id === active); const sheets = layout?.sheets || []; const sheet = sheets[page];
  const jig = !!project?.profile.jig;
  const sheetLabel = jig ? t('Caricamento / batch', 'Loading / batch') : labels.sheets;
  const hasErrors = findings.some(finding => finding.severity === 'error');
  const total = project?.cards.reduce((sum, value) => sum + value.quantity, 0) || 0;
  const chooseCard = (value: Card) => { setActive(value.id); setSelected([value.id]); };
  const sideControls = <div className="row wrap"><div className="segmented" aria-label={t('Lato', 'Side')}>{(['front', 'back'] as const).map(value => <button key={value} aria-pressed={side === value} onClick={() => setSide(value)}>{labels[value]}</button>)}</div><label className="compact-select">{t('Livello', 'Layer')}<select value={layer} onChange={event => setLayer(event.target.value as LayerKey)}>{(['artwork', 'white', 'varnish'] as const).map(value => <option value={value} key={value}>{labels[value]}</option>)}</select></label><label className="check"><input type="checkbox" checked={guides} onChange={event => setGuides(event.target.checked)} />{t('Guide', 'Guides')}</label></div>;
  return <div className="app-shell" data-history={historyVersion}>
    <a className="skip-link" href="#workspace">{t('Vai al contenuto', 'Skip to content')}</a>
    <aside className="sidebar">
      <a href="/" className="brand" aria-label="Lorebound Print Studio"><span><img className="brand-wordmark" src="/branding/lorebound-wordmark-black-transparent.png" width="1074" height="332" alt="" /><small>PRINT STUDIO</small></span></a>
      <p className="sidebar-kicker">{t('IL TUO LABORATORIO CREATIVO', 'YOUR CREATIVE WORKSHOP')}</p>
      <nav aria-label={t('Navigazione principale', 'Main navigation')}>
        {tabs.map(value => <button key={value} className={'nav-item' + (tab === value ? ' active' : '')} aria-current={tab === value ? 'page' : undefined} disabled={busy || (value !== 'projects' && value !== 'machines' && !project)} onClick={() => setTab(value)}>
          <span className={'materia-orb materia-orb--' + symbols[value]} aria-hidden="true" />
          {value === 'sheets' ? sheetLabel : labels[value]}
          {value === 'cards' && project && <small>{project.cards.length}</small>}
          {value === 'preflight' && findings.length > 0 && <small>{findings.length}</small>}
        </button>)}
      </nav>
      <div className="sidebar-bottom">
        <span className="local-indicator"><i />{labels.local}</span>
        <label className="compact-select"><span className="sr-only">{labels.language}</span><select value={locale} onChange={event => setLocale(event.target.value as Locale)}><option value="it">Italiano</option><option value="en">English</option></select></label>
        <MateriaPreferences locale={locale} />
        <p>LOREBOUND / MATERIA EDITION</p>
      </div>
    </aside>
    <div className="main-shell"><header className="topbar"><div className="breadcrumb">{labels.projects}<span>/</span><strong>{project?.name || t('Il tuo spazio creativo', 'Your creative space')}</strong></div><div className="row"><span className="save-status" role="status">{busy ? labels.saving : project ? labels.saved + ' · r' + project.revision : labels.local}</span><span className="draft-pill">{labels.draft}</span></div></header>
      <main id="workspace" tabIndex={-1} aria-busy={busy || initializing}><div className="page-heading"><div><span className="eyebrow">{t('DAL FILE ALLA CARTA, CON CURA.', 'FROM FILE TO CARD, WITH CARE.')}</span><h1>{tab === 'sheets' ? sheetLabel : labels[tab]}<span className="heading-dot">.</span></h1><p>{tab === 'projects' ? t('Uno spazio per ogni idea. Tutto sul tuo dispositivo.', 'A space for every idea. Everything on your device.') : project?.name}</p></div>{project && tab !== 'projects' && <div className="row"><button className="icon-button" disabled={busy || conflict || !undoStack.current.length} title={labels.undo} aria-label={labels.undo} onClick={() => history(false)}>↶</button><button className="icon-button" disabled={busy || conflict || !redoStack.current.length} title={labels.redo} aria-label={labels.redo} onClick={() => history(true)}>↷</button>{tab !== 'import' && <button className="primary" disabled={busy} onClick={() => setTab('import')}>＋ {labels.import}</button>}</div>}</div>
      {error && <div className="notice error" role="alert"><strong>{t('Operazione non completata', 'Operation not completed')}</strong><p>{error}</p>{conflict && <p>{t('Il progetto è cambiato sul server. Ricaricalo prima di continuare; nessuna modifica è stata sovrascritta.', 'The project changed on the server. Reload before continuing; no changes were overwritten.')}</p>}<button disabled={busy} onClick={() => project ? openProject(project.id) : load()}>{project ? labels.reload : labels.retry}</button>{!conflict && <button className="text-button" onClick={() => setError('')}>{t('Chiudi avviso', 'Dismiss')}</button>}</div>}
      {initializing && <div className="panel loading" role="status">{labels.busy}</div>}
      {!initializing && <div hidden={tab !== 'machines'}><Machines project={project} layout={analyzing || analysisError ? null : layout} locale={locale} locked={saving || conflict || analyzing || !!analysisError} onBusyChange={machineBusy} /></div>}
      {!initializing && tab === 'projects' && <><section className="project-hero"><div><span className="eyebrow">{t('FATTO PER LE TUE IDEE', 'MADE FOR YOUR IDEAS')}</span><h2>{t('Dai forma al tuo', 'Bring your next')}<br /><em>{t('prossimo mazzo.', 'deck to life.')}</em></h2><p>{t('Importa le illustrazioni, cura ogni dettaglio e prepara i fogli. Senza cloud, senza distrazioni.', 'Import artwork, refine every detail, and prepare your sheets. No cloud. No distractions.')}</p><form className="row wrap" onSubmit={event => { event.preventDefault(); createProject(); }}><label><span className="sr-only">{labels.name}</span><input aria-label={labels.name} value={newName} placeholder={labels.newProject} maxLength={200} disabled={busy} onChange={event => setNewName(event.target.value)} /></label><button className="primary" disabled={busy}>＋ {labels.create}</button></form></div></section><div className="row between section-title"><h2>{t('I tuoi progetti', 'Your projects')} <span className="count">{projects.filter(value => !value.archived).length}</span></h2><div className="row wrap"><Upload label={labels.restore} zip onFiles={restore} disabled={busy} /><button disabled={busy} onClick={() => createProject(true)}>{labels.sample}</button></div></div><div className="project-grid">{projects.filter(value => !value.archived).map(value => <article className="project-tile" key={value.id}><button className="project-cover" disabled={busy} onClick={() => openProject(value.id)} aria-label={labels.open + ' ' + value.name}>{value.cards[0]?.front.artwork ? <img src={previewURL(value.cards[0].front.artwork)} alt="" loading="lazy" /> : <img className="brand-symbol" src="/branding/lorebound-symbol.png" width="1254" height="1254" alt="" />}<span className="cover-badge">{value.geometry.width / 1000} × {value.geometry.height / 1000} mm</span></button><div className="project-info"><h3>{value.name}</h3><p>{value.cards.length} {labels.cards.toLowerCase()} · {value.dpi} DPI · r{value.revision}</p><p className="fine-print">{new Date(value.updated_at).toLocaleString(locale)}</p><div className="row wrap"><button className="primary small" disabled={busy} onClick={() => openProject(value.id)}>{labels.open} ↗</button><button className="text-button small" disabled={busy} onClick={() => { void run(async () => { const next = await api<Project>(projectURL(value.id) + '/duplicate', { method: 'POST' }); accept(next); clearHistory(); setTab('cards'); }); }}>{labels.duplicate}</button><button className="text-button small danger" disabled={busy} onClick={() => { if (!window.confirm(t('Archiviare il progetto? I file originali restano conservati.', 'Archive this project? Original files are retained.'))) return; void run(async () => { await api<void>(projectURL(value.id), { method: 'DELETE' }); setProjects(current => current.filter(item => item.id !== value.id)); if (projectRef.current?.id === value.id) { projectRef.current = null; setProject(null); clearHistory(); remember('project', ''); } }); }}>{labels.archive}</button></div></div></article>)}</div>{!projects.some(value => !value.archived) && <p className="empty-message">{t('Il tuo primo progetto ti aspetta. Crea un progetto o esplora le carte di esempio.', 'Your first project is waiting. Create a project or explore the sample cards.')}</p>}</>}
      {project && tab !== 'projects' && <><div className="hardware-banner"><span aria-hidden="true">△</span><span><strong>{labels.hardware}.</strong> {t('Solo bozze: crocini dal PDF solo se selezionati; stampa e taglio non verificati fisicamente.', 'Drafts only: PDF marks only when selected; printing and cutting are not physically verified.')}</span><button className="text-button" disabled={busy} onClick={() => setTab('settings')}>{t('Dettagli', 'Details')} ↗</button></div><fieldset className="workspace-fieldset" disabled={busy || conflict}><legend className="sr-only">{labels[tab]}</legend>
      {tab === 'import' && <><section className={'drop-zone' + (dragging ? ' dragging' : '')} onDragOver={event => { event.preventDefault(); if (!busy) setDragging(true); }} onDragLeave={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false); }} onDrop={event => { event.preventDefault(); setDragging(false); if (!busy) importFiles(Array.from(event.dataTransfer.files)); }}><div className="drop-icon" aria-hidden="true">↥</div><span className="eyebrow">{t('QUI INIZIA LA MAGIA', 'HERE IS WHERE IT BEGINS')}</span><h2>{labels.drop}</h2><p>{labels.dropHint}</p><Upload label={labels.importFiles} multiple zip onFiles={importFiles} disabled={busy} /><p className="fine-print">{t('Massimo 128 MiB per caricamento. Gli originali rimangono intatti. I duplicati vengono riutilizzati, mai sovrascritti.', 'Maximum 128 MiB per upload. Originals remain intact. Duplicates are reused, never overwritten.')}</p></section><div className="settings-grid import-help"><section className="panel"><span className="eyebrow">01 / {t('IMMAGINI', 'IMAGES')}</span><h3>{t('Un file, una carta.', 'One file, one card.')}</h3><p>{t('Seleziona più immagini per creare le carte in ordine naturale. Puoi cambiare quantità, retro e livelli nell’editor.', 'Select multiple images to create cards in natural order. Change quantities, backs and layers in the editor.')}</p><button onClick={loadSample}>{labels.sample} ↗</button></section><section className="panel"><span className="eyebrow">02 / ZIP</span><h3>{t('Ogni livello al posto giusto.', 'Every layer in its place.')}</h3><p>{t('Usa nomi espliciti o un manifest.json. Le associazioni ambigue sono rifiutate: rinomina i file e riprova.', 'Use explicit filenames or a manifest.json. Ambiguous mappings are rejected: rename the files and retry.')}</p><code>name.front.png<br />name.back.png<br />name.front.white.png<br />name.back.varnish.png</code><details><summary>{t('Formato manifest', 'Manifest format')}</summary><pre>{JSON.stringify({ cards: [{ name: 'Carta 01', quantity: 1, front: { artwork: 'front.png', white: 'white.png' }, back: { artwork: 'back.png' } }] }, null, 2)}</pre></details></section></div></>}
      {warnings.length > 0 && (tab === 'cards' || tab === 'import') && <div className="notice warning" role="status"><strong>{labels.warnings}</strong><ul>{warnings.map((value, index) => <li key={index}>{value}</li>)}</ul><button className="text-button" onClick={() => setWarnings([])}>{t('Chiudi avvisi', 'Dismiss warnings')}</button></div>}
      {tab === 'cards' && <>{project.cards.length ? <><div className="workspace-toolbar"><div className="row wrap"><span className="metric">{project.cards.length} {labels.cards.toLowerCase()}<small>{total} {t('copie totali', 'total copies')}</small></span><button className="text-button" onClick={() => setSelected(selected.length === project.cards.length ? [] : project.cards.map(value => value.id))}>{selected.length === project.cards.length ? t('Deseleziona tutte', 'Deselect all') : labels.all}</button><span className="fine-print">{selected.length} {labels.selected}</span></div>{sideControls}</div><div className="editor-layout"><section className="card-library" aria-label={labels.cards}>{project.cards.map((value, index) => <article className={'card-list-item' + (value.id === active ? ' active' : '')} key={value.id}><label className="card-checkbox"><span className="sr-only">{labels.select + ' ' + value.name}</span><input type="checkbox" checked={selected.includes(value.id)} onChange={event => setSelected(current => event.target.checked ? [...current, value.id] : current.filter(id => id !== value.id))} /></label><button className="card-choice" aria-pressed={value.id === active} onClick={() => chooseCard(value)}>{value.front.artwork ? <img src={previewURL(value.front.artwork)} alt="" loading="lazy" /> : <span>◇</span>}<span><small>{String(index + 1).padStart(2, '0')}</small><strong>{value.name}</strong><small>×{value.quantity}</small></span></button></article>)}</section><section className="card-stage">{card && <Preview assets={assets} project={project} card={card} side={side} layer={layer} locale={locale} guides={guides} />}</section>{card && <CardEditor project={project} card={card} ids={selected} side={side} assets={assets} edit={edit} uploadAsset={uploadAsset} locale={locale} labels={labels} />}</div></> : <EmptyState title={labels.empty} message={labels.start} action={labels.importFiles} onAction={() => setTab('import')} />}</>}
      {tab === 'sheets' && <>
        <div className="workspace-toolbar">{sideControls}<div className="row">
          <button disabled={page === 0 || !sheets.length} onClick={() => setPage(value => value - 1)} aria-label={labels.previous}>←</button>
          <span>{jig ? t('Caricamento', 'Batch') : t('Foglio', 'Sheet')} {sheets.length ? page + 1 : 0} / {sheets.length}</span>
          <button disabled={page >= sheets.length - 1} onClick={() => setPage(value => value + 1)} aria-label={labels.next}>→</button>
        </div></div>
        <AnalysisStatus analyzing={analyzing} error={analysisError} locale={locale} />
        <div className="sheet-layout">
          <section className="panel sheet-stage">{sheet ? <Preview assets={assets} project={project} sheet={sheet} side={side} layer={layer} selected={active} onSelect={id => { setActive(id); setSelected([id]); setTab('cards'); }} locale={locale} guides={guides} /> : !analyzing && !analysisError && <EmptyState title={labels.empty} message={labels.start} action={labels.importFiles} onAction={() => setTab('import')} />}</section>
          <aside className="panel sheet-summary">
            <span className="eyebrow">{jig ? t('CARICAMENTO DEL JIG', 'JIG LOADING') : t('IL FOGLIO, IN NUMERI', 'YOUR SHEET, IN NUMBERS')}</span>
            <h2>{project.profile.name}</h2>
            <dl>
              <div><dt>{t('Formato', 'Format')}</dt><dd>{project.profile.page_width / 1000} × {project.profile.page_height / 1000} mm</dd></div>
              <div><dt>{t('Griglia', 'Grid')}</dt><dd>{layout ? layout.columns + ' × ' + layout.rows : '—'}</dd></div>
              <div><dt>{t('Capacità', 'Capacity')}</dt><dd>{layout?.capacity ?? '—'}</dd></div>
              <div><dt>{jig ? t('Carte caricate', 'Loaded cards') : t('Carte sul foglio', 'Cards on sheet')}</dt><dd>{sheet?.placements.length ?? 0}</dd></div>
              {jig && <div><dt>{t('Fogli A4 da pretagliare', 'A4 sheets to pre-cut')}</dt><dd>{layout?.cut_sheets?.length ?? 0}</dd></div>}
              <div><dt>DPI</dt><dd>{project.dpi}</dd></div>
              <div><dt>Duplex</dt><dd>{jig ? t('Singole carte, stessa tasca', 'Individual cards, same pocket') : project.flip === 'long' ? t('Bordo lungo', 'Long edge') : t('Bordo corto', 'Short edge')}</dd></div>
            </dl>
            {layout?.reason && <div className="notice">{layout.reason}</div>}
            <p className="fine-print">{jig ? t('TOP = incavi circolari in alto. Appoggia ogni carta a sinistra e in basso; lascia vuote le tasche non assegnate. Per il retro gira ogni carta come una pagina, mantenendo TOP in alto, e rimettila nella stessa tasca. Non girare il vassoio.', 'TOP = circular notches at the top. Seat each card left and bottom; leave unassigned pockets empty. For the back turn each card like a book page, keeping TOP at the top, and return it to the same pocket. Do not flip the carrier.') : t('Le posizioni vengono dal server in micrometri. Il retro cambia posizione, non specchia l’illustrazione. Clicca una carta per modificarla.', 'Positions come from the server in micrometres. The back changes position without mirroring artwork. Click a card to edit it.')}</p>
            <button onClick={() => setTab('settings')}>{labels.settings} ↗</button>
            <h3>{jig ? t('Distinta di caricamento', 'Loading list') : t('Ordine sul foglio', 'Sheet order')}</h3>
            <ol className="placement-list">{(sheet?.placements || []).map(value => <li key={value.slot + '-' + value.card_id + '-' + value.copy}>
              <button className="text-button" onClick={() => { setActive(value.card_id); setSelected([value.card_id]); setTab('cards'); }}>
                {jig && <>{t('Tasca', 'Pocket')} {value.slot + 1}: </>}{project.cards.find(item => item.id === value.card_id)?.name} · #{value.copy}
              </button>
              {jig && <small>{t('Pretaglio A4', 'A4 pre-cut')} {value.cut_sheet} · {t('posizione', 'position')} {(value.cut_slot ?? 0) + 1}</small>}
            </li>)}</ol>
          </aside>
        </div>
      </>}
      {tab === 'preflight' && <><AnalysisStatus analyzing={analyzing} error={analysisError} locale={locale} /><section className="panel"><div className="section-heading"><span className="eyebrow">{t('PRIMA DI ESPORTARE', 'BEFORE YOU EXPORT')}</span><h2>{t('Ogni dettaglio conta.', 'Every detail matters.')}</h2><p>{t('Controlli sui file, sulle dimensioni e sui livelli. Non sostituiscono le prove fisiche.', 'Checks on files, dimensions and layers. These do not replace physical tests.')}</p></div>{!analyzing && !analysisError && findings.length === 0 && <div className="notice">{t('Nessuna segnalazione dal controllo automatico. Hardware comunque non verificato.', 'No automated findings. Hardware remains unverified.')}</div>}<div className="finding-list">{findings.map((finding, index) => <article className={'finding ' + finding.severity} key={finding.code + index}><span className="finding-symbol" aria-hidden="true">{finding.severity === 'error' ? '!' : '△'}</span><div><span className="eyebrow">{finding.severity.toUpperCase()} / {finding.code}</span><p>{finding.message}</p>{finding.field && <code>{finding.field}</code>}</div><button onClick={() => { if (finding.card_id) { setActive(finding.card_id); setSelected([finding.card_id]); setTab('cards'); } else setTab('settings'); }}>{t('Esamina', 'Review')} ↗</button></article>)}</div></section></>}
      {tab === 'export' && jig && <section className="panel">
        <h2>{t('Pretaglio e caricamenti separati', 'Separate pre-cutting and loading')}</h2>
        <p>{layout?.cut_sheets?.length ?? 0} {t('fogli A4 di supporti vuoti', 'A4 sheets of blank stock')} · {sheets.length} {t('caricamenti sul jig da cinque tasche', 'loads on the five-pocket jig')}.</p>
        <p>{t('Nel pacchetto: precut/*.dxf per Studio Basic oppure gli stessi tagli in SVG per Designer; loading.csv associa carta, copia e tasca; batch-NNN/ contiene i sei PNG fronte/retro bianco, colore e vernice sul canvas 324 × 107,9 mm.', 'Package: precut/*.dxf for Studio Basic or the same cuts in SVG for Designer; loading.csv maps card, copy and pocket; batch-NNN/ contains six front/back white, color and varnish PNGs on the 324 × 107.9 mm canvas.')}</p>
        <p>{t('Importa un solo formato di taglio, non DXF e SVG insieme. Le maschere sono bianche su sfondo trasparente: conserva l’alpha, W/H e X/Y dei PNG. In xTool Studio: White Only → Color Only → Varnish Only, senza muovere le carte. Non appiattire le maschere su nero/bianco e non usare White+Color automatico sul colore. Caricamento e avvio dei job sono manuali; non viene generato un file nativo .xs.', 'Import one cutting format, not DXF and SVG together. Masks are white on transparent: preserve PNG alpha, W/H and X/Y. In xTool Studio: White Only → Color Only → Varnish Only, without moving cards. Do not flatten masks onto black/white or use automatic White+Color on artwork. Loading and job start are manual; no native .xs file is generated.')}</p>
        <p className="notice warning">{t('L’abbondanza opzionale spruzza oltre la carta e sporca il jig. Il controllo di canvas, collisioni ed esclusioni non certifica la distanza fisica dalla testina: misurala prima di stampare. I tagli A4 restano quelli originali, senza crocini.', 'Optional bleed oversprays the card and soils the jig. Canvas, collision and exclusion checks do not certify physical head clearance: measure it before printing. A4 cuts remain the original no-marks paths.')}</p>
      </section>}
      {tab === 'export' && <div className="export-grid"><section className="panel export-setup"><span className="eyebrow">{t('DALLO STUDIO AL FOGLIO', 'FROM STUDIO TO SHEET')}</span><h2>{t('Pronto per una prova?', 'Ready for a proof?')}</h2><p>{t('Un pacchetto completo, generato dal server dalla revisione salvata. Gli originali non cambiano.', 'A complete package generated by the server from the saved revision. Originals stay unchanged.')}</p><dl><div><dt>{labels.cards}</dt><dd>{project.cards.length} / {total} {t('copie', 'copies')}</dd></div><div><dt>{labels.sheets}</dt><dd>{layout?.sheets.length ?? '—'}</dd></div><div><dt>{t('Revisione', 'Revision')}</dt><dd>{project.revision}</dd></div><div><dt>{t('Risoluzione', 'Resolution')}</dt><dd>{project.dpi} DPI</dd></div><div><dt>{t('Profilo', 'Profile')}</dt><dd>{project.profile.name} · v{project.profile.version}</dd></div></dl><div className="notice warning"><strong>{labels.draft} / {labels.hardware}</strong><p>{t('Nessuna garanzia di allineamento Omni/Cameo. Crocini inclusi solo con riferimento PDF selezionato. Verifica scala, maschere, ribaltamento e taglio prima dell’uso.', 'No guarantee of Omni/Cameo registration. Marks are included only with a selected PDF reference. Verify scale, masks, flip and cutting before use.')}</p></div><AnalysisStatus analyzing={analyzing} error={analysisError} locale={locale} />{hasErrors && <div className="notice error">{t('Risolvi gli errori prima di esportare.', 'Resolve errors before exporting.')}<button className="text-button" onClick={() => setTab('preflight')}>{labels.preflight} ↗</button></div>}<button className="primary large" disabled={!project.cards.length || analyzing || !!analysisError || hasErrors || !layout?.sheets.length || !!job && !terminal(job)} onClick={startExport}>{t('Genera bozza ZIP', 'Generate draft ZIP')} ↗</button><p className="fine-print">{t('Livelli raster allineati, tracciati di taglio e manifest nel pacchetto. Nessuna elaborazione finale nel browser.', 'Aligned raster layers, cut paths and manifest in the package. No final rendering in the browser.')}</p></section><section className="panel job-panel"><span className="eyebrow">{t('ESPORTAZIONE', 'EXPORT JOB')}</span>{job ? <><h2>{t('Revisione', 'Revision')} {job.revision}</h2><p className="fine-print">{job.project_id === project.id ? project.name : job.project_id}</p><div className={'job-state ' + job.status}>{job.status}</div><progress max={1} value={Math.max(0, Math.min(1, job.progress))} aria-label={t('Avanzamento esportazione', 'Export progress')} /><div className="row between"><span role="status" aria-live="polite">{job.message}</span><strong>{Math.round(job.progress * 100)}%</strong></div>{job.error && <div className="notice error" role="alert">{job.error}</div>}{streamError && <div className="notice warning">{streamError}</div>}<p className="fine-print">{t('Istantanea immutabile', 'Immutable snapshot')} · {new Date(job.created_at).toLocaleString(locale)}</p><div className="row">{!terminal(job) && <button onClick={() => { void run(async () => { const result = await api<Job>('/api/jobs/' + encodeURIComponent(job.id) + '/cancel', { method: 'POST' }); setJob(result); }); }}>{labels.cancel}</button>}{job.status === 'completed' && <a className="button primary" href={'/api/jobs/' + encodeURIComponent(job.id) + '/download'} download>{labels.download} ↓</a>}{terminal(job) && job.status !== 'completed' && <button disabled={hasErrors || analyzing || !!analysisError || !project.cards.length} onClick={startExport}>{t('Nuova esportazione', 'New export')}</button>}</div></> : <div className="job-empty"><span aria-hidden="true">↗</span><h3>{t('Il tuo prossimo pacchetto.', 'Your next package.')}</h3><p>{t('Avvia una bozza per seguire qui l’avanzamento e scaricare i file.', 'Start a draft to track progress and download your files here.')}</p></div>}</section></div>}
      {tab === 'settings' && <><Settings project={project} assets={assets} edit={edit} uploadAsset={uploadAsset} locale={locale} labels={labels} /><section className="panel backup-panel"><div><span className="eyebrow">{t('I TUOI FILE, CON TE', 'YOUR FILES, WITH YOU')}</span><h2>{t('Backup portabile', 'Portable backup')}</h2><p>{t('Progetto e originali in un ZIP. Il ripristino crea un nuovo progetto, senza sovrascrivere quello attuale.', 'Project and originals in a ZIP. Restoring creates a new project without overwriting the current one.')}</p></div><div className="row wrap"><a className="button" href={projectURL(project.id) + '/backup'} download>{labels.backup} ↓</a><Upload label={labels.restore} zip onFiles={restore} disabled={busy} /></div></section></>}
      </fieldset></>}
      <footer className="app-footer"><a className="footer-brand" href="/" aria-label="Lorebound Print Studio"><img className="brand-wordmark" src="/branding/lorebound-wordmark-black-transparent.png" width="1074" height="332" alt="" /><span>PRINT STUDIO</span></a><span>{t('Creato per creare. Conservato in locale.', 'Made for making. Kept local.')}</span></footer>
      </main>
    </div>
  </div>;
}
function EmptyState({ title, message, action, onAction }: { title: string; message: string; action: string; onAction: () => void }) { return <div className="empty-state"><img className="brand-symbol" src="/branding/lorebound-symbol.png" width="1254" height="1254" alt="" /><h2>{title}</h2><p>{message}</p><button className="primary" onClick={onAction}>＋ {action}</button></div>; }
function AnalysisStatus({ analyzing, error, locale }: { analyzing: boolean; error: string; locale: Locale }) { return analyzing ? <div className="notice" role="status">{text(locale, 'Calcolo impaginazione e controlli…', 'Calculating layout and preflight…')}</div> : error ? <div className="notice error" role="alert">{error}</div> : null; }
