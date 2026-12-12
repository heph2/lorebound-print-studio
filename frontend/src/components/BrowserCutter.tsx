import { useEffect, useRef, useState } from 'react';
import { APIError, errorMessage } from '../lib/api';
import { sameDevice, type CutPayload, type CutSettings } from '../lib/bridge';
import { CameoBrowser, browserBluetoothSupport, reserveBrowserCut, settleBrowserCut, unsettledBrowserCuts, withCameoRecoveryLock, type CameoInfo } from '../lib/cameo-browser';
import { abandonBrowserCut, cancelBrowserCut, closeBrowserCutSession, createBrowserCutSession, getBrowserCut, listBrowserCuts, prepareBrowserCut, reportBrowserCut, startBrowserCut, type BrowserCutJob, type BrowserCutPreparation, type BrowserCutStatus, type BrowserCutterCapability } from '../lib/browser-cutter-api';
import { text, type Locale } from '../lib/i18n';
import type { LayoutResult, Project } from '../lib/model';

type Phase = 'idle' | 'connecting' | 'preparing' | 'starting' | 'cutting' | 'reporting' | 'recovering';
type WakeLock = { release(): Promise<void> };
interface Attempt { job: BrowserCutJob; capability: BrowserCutterCapability; context: string; controller: AbortController; interrupted: boolean; reserved: boolean; startSent: boolean; recovery?: Promise<void> }
const equalJSON = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

function freeze<T>(value: T): T {
  if (value && typeof value === 'object' && !Object.isFrozen(value)) {
    for (const child of Object.values(value)) freeze(child);
    Object.freeze(value);
  }
  return value;
}

async function checkedPreview(job: BrowserCutJob, capability: BrowserCutterCapability, preparation: BrowserCutPreparation): Promise<BrowserCutJob> {
  if (job.kind !== 'cut' || job.status !== 'prepared' || job.session_id !== capability.session.id || !job.payload || !job.payload_json || !/^[a-f0-9]{64}$/.test(job.payload_sha256) || Date.parse(job.expires_at) <= Date.now() || !Number.isFinite(Date.parse(job.expires_at))) throw new Error('Invalid or expired browser cut plan.');
  const digest = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(job.payload_json))), value => value.toString(16).padStart(2, '0')).join('');
  const payload = JSON.parse(job.payload_json) as CutPayload;
  if (digest !== job.payload_sha256 || !equalJSON(payload, job.payload) || payload.schema_version !== 1 || payload.project_id !== preparation.project_id || payload.revision !== preparation.revision || payload.cut_sheet !== preparation.cut_sheet || !equalJSON(payload.settings, preparation.settings) || !equalJSON(payload.device, capability.session.device) || !equalJSON(job.device, payload.device) || payload.page_width_mm !== 210 || payload.page_height_mm !== 297 || payload.registration !== false || !Array.isArray(payload.paths) || !payload.paths.length) throw new Error('The preview does not match the saved project, settings, device or SHA-256.');
  for (const path of payload.paths) {
    if (!Array.isArray(path) || path.length < 2 || !equalJSON(path[0], path[path.length - 1])) throw new Error('Invalid open cut path.');
    for (const point of path) if (!Array.isArray(point) || point.length !== 2 || !point.every(Number.isFinite) || point[0] < 0 || point[0] > 210 || point[1] < 0 || point[1] > 297) throw new Error('Cut path is outside the A4 preview.');
  }
  return freeze({ ...job, payload });
}

function assertSamePlan(preview: BrowserCutJob, received: BrowserCutJob, status: BrowserCutStatus): void {
  if (received.status !== status || received.kind !== 'cut' || received.id !== preview.id || received.session_id !== preview.session_id || received.created_at !== preview.created_at || received.expires_at !== preview.expires_at || received.payload_json !== preview.payload_json || received.payload_sha256 !== preview.payload_sha256 || !equalJSON(received.payload, preview.payload) || !equalJSON(received.device, preview.device)) throw new Error('The acknowledged cut plan changed. Nothing may be replayed.');
}

export default function BrowserCutter({ project, layout, locale, locked, onBusyChange }: { project: Project | null; layout: LayoutResult | null; locale: Locale; locked: boolean; onBusyChange?: (busy: boolean) => void }) {
  const t = (it: string, en: string) => text(locale, it, en);
  const [support] = useState(browserBluetoothSupport);
  const [info, setInfo] = useState<CameoInfo | null>(null);
  const [session, setSession] = useState<BrowserCutterCapability['session'] | null>(null);
  const [settings, setSettings] = useState<CutSettings>({ speed: 1, force: 1, depth: 0, passes: 1, tool: 'autoblade', mat: 'cameo_12x12' });
  const [sheet, setSheet] = useState(1);
  const [plan, setPlan] = useState<BrowserCutJob | null>(null);
  const [matLoaded, setMatLoaded] = useState(false);
  const [jobs, setJobs] = useState<BrowserCutJob[]>([]);
  const [phase, setPhase] = useState<Phase>('idle');
  const [error, setError] = useState('');
  const [warning, setWarning] = useState('');
  const [recoveryReady, setRecoveryReady] = useState(false);
  const [localAttempts, setLocalAttempts] = useState<string[]>([]);
  const [now, setNow] = useState(Date.now);
  const mounted = useRef(true);
  const gate = useRef(false);
  const operation = useRef<AbortController | null>(null);
  const driver = useRef<CameoBrowser | null>(null);
  const capability = useRef<BrowserCutterCapability | null>(null);
  const active = useRef<Attempt | null>(null);
  const attempted = useRef(new Set<string>());
  const wakeLock = useRef<WakeLock | null>(null);
  const busyCallback = useRef(onBusyChange); busyCallback.current = onBusyChange;
  const interruptRef = useRef<(reason: string) => void>(() => {});
  const context = JSON.stringify([project?.id, project?.revision, project?.profile.jig, project?.archived, locked, session?.id, info?.device, info?.firmware, settings, sheet]);
  const currentContext = useRef(context); currentContext.current = context;
  const planContext = useRef('');
  const pending = phase !== 'idle';
  const statuses: Record<BrowserCutStatus, string> = { prepared: t('Preparato', 'Prepared'), running: t('In esecuzione', 'Running'), completed: t('Completato', 'Completed'), failed: t('Fallito', 'Failed'), uncertain: t('Esito incerto', 'Uncertain'), cancelled: t('Annullato', 'Cancelled'), expired: t('Scaduto', 'Expired') };
  const stopGuidance = t('Usa subito Pausa/Annulla sulla Cameo per fermarla. La disconnessione impedisce nuovi invii dal browser, ma non ferma i comandi già nel buffer. Ispeziona macchina e materiale; non ripetere automaticamente il taglio.', 'Use the Cameo’s physical Pause/Cancel to stop it. Disconnecting prevents further browser sends, but does not stop buffered commands. Inspect the machine and material; never automatically repeat the cut.');

  const record = (job: BrowserCutJob) => {
    if (!mounted.current) return;
    setJobs(previous => [job, ...previous.filter(value => value.id !== job.id)].slice(0, 50));
    // History updates never replace the immutable preview under its confirmation.
  };
  const finish = (controller: AbortController) => {
    if (operation.current !== controller) return;
    operation.current = null; gate.current = false;
    if (mounted.current) { setPhase('idle'); busyCallback.current?.(false); }
  };
  const run = async (nextPhase: Phase, action: (signal: AbortSignal) => Promise<void>) => {
    if (gate.current) return;
    const controller = new AbortController(); operation.current = controller; gate.current = true;
    setPhase(nextPhase); setError(''); busyCallback.current?.(true);
    try { await action(controller.signal); }
    catch (reason) { if (mounted.current && !controller.signal.aborted) setError(errorMessage(reason)); }
    finally { finish(controller); }
  };
  const releaseWakeLock = () => { const held = wakeLock.current; wakeLock.current = null; if (held) void held.release().catch(() => {}); };
  const interrupt = (reason: string) => {
    const attempt = active.current;
    if (!attempt || attempt.interrupted) return;
    attempt.interrupted = true;
    attempt.controller.abort();
    if (mounted.current) { setWarning(reason + ' ' + stopGuidance); setPlan(null); setMatLoaded(false); }
    // No motion retry: a lost /start ACK is indistinguishable from an accepted start.
    attempt.recovery = (async () => {
      try {
        const result = attempt.startSent ? await abandonBrowserCut(attempt.job.id, true) : await cancelBrowserCut(attempt.job.id);
        record(result);
        if (attempt.reserved) await settleBrowserCut(attempt.job.id, result.status);
      } catch {
        if (mounted.current) setRecoveryReady(false);
        // The durable reservation survives for read-only/manual recovery after reload.
      }
    })();
    driver.current?.disconnect();
    releaseWakeLock();
  };
  interruptRef.current = interrupt;
  const dropConnection = () => {
    const previous = capability.current; capability.current = null;
    if (mounted.current) { setInfo(null); setSession(null); setPlan(null); setMatLoaded(false); }
    if (previous) void closeBrowserCutSession(previous, true).catch(() => {
      if (mounted.current) setError(t('Chiusura della sessione non confermata. Nessuna riconnessione automatica.', 'Session closure was not acknowledged. There is no automatic reconnection.'));
    });
  };
  const disconnect = () => {
    if (active.current) interrupt(t('Invio interrotto.', 'Sending interrupted.'));
    driver.current?.disconnect();
    dropConnection();
  };
  const assertCurrent = (attempt: Attempt) => {
    if (attempt.interrupted || active.current !== attempt || !mounted.current || document.visibilityState !== 'visible' || currentContext.current !== attempt.context || capability.current !== attempt.capability || !driver.current?.connected || !sameDevice(driver.current.info?.device || null, attempt.job.device) || Date.parse(attempt.capability.session.expires_at) <= Date.now()) throw new Error('Cut context, visible tab or connection changed; do not retry.');
  };
  const recoverLedger = async (signal: AbortSignal) => {
    const entries = await unsettledBrowserCuts();
    if (signal.aborted || !mounted.current) return;
    setLocalAttempts(entries.map(entry => entry.id));
    const failures: string[] = [];
    let uncertain = false;
    for (const entry of entries) {
      if (signal.aborted) return;
      try {
        let job = await getBrowserCut(entry.id, signal);
        if (job.status === 'running') job = await abandonBrowserCut(job.id);
        else if (job.status === 'prepared') job = await cancelBrowserCut(job.id, signal);
        if (job.status === 'prepared' || job.status === 'running') throw new Error('Attempt still active.');
        await settleBrowserCut(entry.id, job.status);
        uncertain ||= job.status === 'uncertain';
        record(job);
      } catch (reason) {
        if (signal.aborted) return;
        if (reason instanceof APIError && reason.status === 404) {
          await settleBrowserCut(entry.id, 'uncertain'); uncertain = true;
        } else failures.push(entry.id + ': ' + errorMessage(reason));
      }
    }
    if (!mounted.current || signal.aborted) return;
    setRecoveryReady(failures.length === 0);
    if (uncertain) setWarning(t('Un tentativo precedente ha esito incerto.', 'A previous attempt has an uncertain outcome.') + ' ' + stopGuidance);
    if (failures.length) setError(t('Recupero non confermato: ', 'Recovery not acknowledged: ') + failures.join('; '));
  };
  const recover = async (signal: AbortSignal) => {
    setRecoveryReady(false);
    // IndexedDB is shared by tabs: never abandon another tab's live controller.
    if (driver.current?.connected && !driver.current.busy) await recoverLedger(signal);
    else await withCameoRecoveryLock(() => recoverLedger(signal));
  };

  useEffect(() => {
    mounted.current = true;
    void run('recovering', async signal => { await recover(signal); const history = await listBrowserCuts(signal); if (!signal.aborted && mounted.current) setJobs(history); });
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    const visibility = () => { if (document.visibilityState !== 'visible') interruptRef.current(t('Scheda non più visibile.', 'Tab is no longer visible.')); };
    const pagehide = () => { interruptRef.current(t('Pagina chiusa o sospesa.', 'Page closed or suspended.')); driver.current?.disconnect(); dropConnection(); };
    const freezePage = () => interruptRef.current(t('Pagina sospesa.', 'Page suspended.'));
    const beforeUnload = (event: BeforeUnloadEvent) => { if (active.current) { interruptRef.current(t('Uscita dalla pagina.', 'Leaving this page.')); event.preventDefault(); } };
    document.addEventListener('visibilitychange', visibility);
    document.addEventListener('freeze', freezePage);
    window.addEventListener('pagehide', pagehide);
    window.addEventListener('beforeunload', beforeUnload);
    return () => {
      mounted.current = false;
      interruptRef.current(t('Controllo browser chiuso.', 'Browser control closed.'));
      driver.current?.disconnect(); dropConnection(); releaseWakeLock();
      operation.current?.abort(); operation.current = null; gate.current = false;
      busyCallback.current?.(false);
      clearInterval(timer);
      document.removeEventListener('visibilitychange', visibility);
      document.removeEventListener('freeze', freezePage);
      window.removeEventListener('pagehide', pagehide);
      window.removeEventListener('beforeunload', beforeUnload);
    };
  }, []);
  useEffect(() => {
    setPlan(null); setMatLoaded(false);
    if (active.current && active.current.context !== context) interruptRef.current(t('Progetto, impostazioni o sessione cambiati.', 'Project, settings or session changed.'));
  }, [context]);
  useEffect(() => { setSheet(1); }, [project?.id, project?.revision]);
  useEffect(() => {
    if (session && Date.parse(session.expires_at) <= now) {
      interruptRef.current(t('Sessione scaduta.', 'Session expired.'));
      driver.current?.disconnect(); dropConnection();
      setError(t('Sessione scaduta: ricollega esplicitamente la Cameo prima di preparare un nuovo piano.', 'Session expired: explicitly reconnect the Cameo before preparing a new plan.'));
    }
  }, [now, session]);

  const connect = () => {
    if (!support.supported || !recoveryReady || capability.current || driver.current?.connected) return;
    void run('connecting', async signal => {
      const candidate = new CameoBrowser(() => {
        if (driver.current !== candidate) return;
        interruptRef.current(t('Connessione Bluetooth persa.', 'Bluetooth connection lost.'));
        dropConnection();
      });
      driver.current = candidate;
      try {
        // Called synchronously in the click stack: no await before requestDevice.
        const verified = await candidate.connect();
        if (signal.aborted || !mounted.current || !candidate.connected) throw new Error('Connection interrupted.');
        const result = await createBrowserCutSession(verified.device, verified.firmware, signal);
        if (signal.aborted || !mounted.current || !candidate.connected || driver.current !== candidate) {
          void closeBrowserCutSession(result, true).catch(() => {});
          throw new Error('Connection interrupted.');
        }
        if (!sameDevice(result.session.device, verified.device) || result.session.firmware !== verified.firmware || !result.token || !Number.isFinite(Date.parse(result.session.expires_at)) || Date.parse(result.session.expires_at) <= Date.now()) {
          void closeBrowserCutSession(result, true).catch(() => {});
          throw new Error('The server session does not match the verified device.');
        }
        capability.current = result; setSession(result.session); setInfo(verified);
      } catch (reason) { candidate.disconnect(); throw reason; }
    });
  };
  const validSettings = Number.isInteger(settings.speed) && settings.speed >= 1 && settings.speed <= 10 && Number.isInteger(settings.force) && settings.force >= 1 && settings.force <= 33 && Number.isInteger(settings.depth) && settings.depth >= 0 && settings.depth <= 10 && Number.isInteger(settings.passes) && settings.passes >= 1 && settings.passes <= 10 && (settings.tool !== 'pen' || settings.depth === 0);
  const cutSheets = layout?.cut_sheets || [];
  const canPrepare = support.supported && recoveryReady && !!info && !!session && !!driver.current?.connected && Date.parse(session.expires_at) > now && validSettings && !!project?.profile.jig && !project.archived && !locked && cutSheets.some(value => value.index === sheet);
  const prepared = plan?.status === 'prepared' && planContext.current === context && Date.parse(plan.expires_at) > now;
  const prepare = () => void run('preparing', async signal => {
    if (!canPrepare || !project || !capability.current) return;
    const auth = capability.current;
    const snapshot = currentContext.current;
    const preparation: BrowserCutPreparation = { project_id: project.id, revision: project.revision, cut_sheet: sheet, settings: { ...settings } };
    const result = await prepareBrowserCut(auth, preparation, signal);
    record(result);
    const preview = await checkedPreview(result, auth, preparation);
    if (!signal.aborted && mounted.current && capability.current === auth && currentContext.current === snapshot && driver.current?.connected) { planContext.current = snapshot; setPlan(preview); setMatLoaded(false); }
  });
  const start = () => {
    if (gate.current || !prepared || !plan || !matLoaded || !canPrepare || !capability.current || attempted.current.has(plan.id) || document.visibilityState !== 'visible') return;
    attempted.current.add(plan.id);
    const controller = new AbortController(); operation.current = controller; gate.current = true;
    const attempt: Attempt = { job: plan, capability: capability.current, context: currentContext.current, controller, interrupted: false, reserved: false, startSent: false };
    active.current = attempt;
    setPhase('starting'); setMatLoaded(false); setError(''); busyCallback.current?.(true);
    const wake = (navigator as Navigator & { wakeLock?: { request(type: 'screen'): Promise<WakeLock> } }).wakeLock;
    if (wake) void wake.request('screen').then(held => {
      if (active.current === attempt && !attempt.interrupted) wakeLock.current = held;
      else void held.release().catch(() => {});
    }).catch(() => {});
    void (async () => {
      try {
        await reserveBrowserCut(attempt.job.id, attempt.job.payload_sha256);
        attempt.reserved = true;
        assertCurrent(attempt);
        if (Date.parse(attempt.job.expires_at) <= Date.now()) throw new Error('Cut plan expired before start.');
        attempt.startSent = true;
        const acknowledged = await startBrowserCut(attempt.capability, attempt.job.id, attempt.job.payload_sha256, controller.signal);
        assertCurrent(attempt);
        assertSamePlan(attempt.job, acknowledged, 'running');
        if (Date.parse(acknowledged.expires_at) <= Date.now()) throw new Error('Cut plan expired before the acknowledged start.');
        record(acknowledged); setPhase('cutting');
        // This is the only motion entry point, after durable reserve and running ACK.
        const result = await driver.current!.execute(freeze(acknowledged));
        assertCurrent(attempt);
        setPhase('reporting');
        const completed = await reportBrowserCut(attempt.capability, attempt.job.id, 'completed', 'Browser cut completed; physical ready confirmed.', result, controller.signal);
        assertCurrent(attempt);
        assertSamePlan(attempt.job, completed, 'completed');
        await settleBrowserCut(attempt.job.id, 'completed');
        record(completed); if (mounted.current) setPlan(null);
      } catch (reason) {
        if (mounted.current) setError(errorMessage(reason));
        interruptRef.current(t('Invio o conferma interrotti: esito incerto.', 'Sending or acknowledgement interrupted: outcome uncertain.'));
        // Interruption already initiated one best-effort reconciliation, never /start again.
        await attempt.recovery;
      } finally {
        if (active.current === attempt) active.current = null;
        releaseWakeLock(); finish(controller);
      }
    })();
  };

  return <div>
    <section className="panel">
      <h2>{t('Cameo 5: Bluetooth diretto', 'Cameo 5: direct Bluetooth')}</h2>
      <p>{t('Su MacBook usa Google Chrome desktop e questo sito in HTTPS. Non serve installare un bridge, aprire un terminale o associare token. Scegli tu la Cameo nel selettore del browser a ogni collegamento; nessuna riconnessione automatica. O1 resta manuale: esporta i PNG e caricali in xTool Studio.', 'On MacBook use desktop Google Chrome and this site over HTTPS. No bridge installation, terminal or token pairing is needed. Explicitly choose the Cameo in the browser chooser each time; there is no automatic reconnection. O1 remains manual: export PNGs and load them in xTool Studio.')}</p>
      {!support.supported && <div className="notice error" role="alert"><strong>{t('Bluetooth diretto non disponibile in questo browser.', 'Direct Bluetooth is unavailable in this browser.')}</strong><p>{support.reason}</p><p>{t('Apri il sito HTTPS in Chrome desktop su Mac, abilita Bluetooth e i permessi di Chrome in macOS. Safari, Firefox e browser iOS non offrono questo flusso. In alternativa seleziona il bridge locale opzionale.', 'Open the HTTPS site in desktop Chrome on Mac, enable Bluetooth and Chrome permissions in macOS. Safari, Firefox and iOS browsers do not provide this workflow. Alternatively select the optional local bridge.')}</p></div>}
      {error && <div className="notice error" role="alert">{error}</div>}
      {warning && <div className="notice error" role="alert">{warning}</div>}
      <p className="notice">{t('Il collegamento legge modello, firmware e stato reale; può inizializzare/reimpostare la sessione BLE ma non taglia. Chiudi Silhouette Studio e altri client. Compatibilità software non significa certificazione fisica: fai una prova su materiale di scarto, vicino alla macchina.', 'Connecting reads the actual model, firmware and ready state; it may initialize/reset the BLE session but does not cut. Close Silhouette Studio and other clients. Software compatibility is not physical certification: test on scrap material while beside the machine.')}</p>
      <div className="row wrap"><button disabled={pending || !support.supported || !recoveryReady || !!session} onClick={connect}>{t('Scegli e verifica Cameo 5', 'Choose and verify Cameo 5')}</button><button disabled={!session && !active.current} onClick={disconnect}>{active.current ? t('Interrompi nuovi invii e disconnetti', 'Interrupt further sends and disconnect') : t('Disconnetti e chiudi sessione', 'Disconnect and close session')}</button></div>
      {info && session ? <div role="status"><p><strong>{info.device.name}</strong> · {info.model} · {t('Firmware verificato', 'Verified firmware')}: <code>{info.firmware}</code> · {info.status}</p><p>{t('Identificatore BLE del browser (non MAC)', 'Browser BLE identifier (not a MAC address)')}: <code>{info.device.id}</code></p><p>{t('Sessione in memoria fino a', 'In-memory session expires at')}: {session.expires_at}</p></div> : <p role="status">{t('Nessuna Cameo collegata e verificata.', 'No connected and verified Cameo.')}</p>}
      <p>{t('Mantieni Mac acceso, sveglio e alimentato e questa scheda visibile fino alla conferma finale. Un eventuale blocco schermo attivo non è una garanzia di sicurezza. Nascondere/sospendere la pagina interrompe gli invii e rende incerto il risultato.', 'Keep the Mac awake, powered and this tab visible until final acknowledgement. A screen wake lock is not a safety guarantee. Hiding/suspending the page interrupts sending and makes the outcome uncertain.')}</p>
      {pending && <p role="status">{({ idle: '', connecting: t('Selezione e verifica in corso…', 'Choosing and verifying…'), preparing: t('Preparazione e verifica hash…', 'Preparing and checking hash…'), starting: t('Prenotazione locale e conferma server…', 'Reserving locally and awaiting server acknowledgement…'), cutting: t('Invio in corso: resta vicino alla Cameo.', 'Sending: stay beside the Cameo.'), reporting: t('Macchina pronta; registrazione esito…', 'Machine ready; acknowledging result…'), recovering: t('Recupero dei tentativi locali; nessun comando alla macchina.', 'Recovering local attempts; no machine commands.') })[phase]}</p>}
    </section>
    <section className="panel">
      <h2>{t('Pretaglio A4 per jig', 'A4 jig pre-cut')}</h2>
      <p>{t('Solo progetto jig salvato, Cameo 5 verificata, portautensile 1 e tappetino 12 × 12. Non carichiamo/espelliamo automaticamente il tappetino e non usiamo crocini. Velocità, forza e profondità non sono preset di produzione.', 'Saved jig project, verified Cameo 5, holder 1 and 12 × 12 mat only. We do not automatically load/eject the mat or use registration marks. Speed, force and depth are not production presets.')}</p>
      {!project?.profile.jig && <p className="notice">{t('Apri un progetto jig salvato per preparare il taglio.', 'Open a saved jig project to prepare a cut.')}</p>}
      <fieldset disabled={pending}><legend>{t('Parametri da verificare sul materiale', 'Material test settings')}</legend><div className="row wrap">
        {(['speed', 'force', 'depth', 'passes'] as const).map(key => <label key={key}>{({ speed: t('Velocità', 'Speed'), force: t('Forza', 'Force'), depth: t('Profondità', 'Depth'), passes: t('Passaggi', 'Passes') })[key]}<input type="number" min={key === 'depth' ? 0 : 1} max={key === 'force' ? 33 : 10} step={1} value={settings[key]} disabled={key === 'depth' && settings.tool === 'pen'} onChange={event => setSettings(previous => ({ ...previous, [key]: Number(event.target.value) }))} /></label>)}
        <label>{t('Utensile', 'Tool')}<select value={settings.tool} onChange={event => setSettings(previous => ({ ...previous, tool: event.target.value as CutSettings['tool'], depth: event.target.value === 'pen' ? 0 : previous.depth }))}><option value="autoblade">AutoBlade</option><option value="pen">{t('Penna', 'Pen')}</option></select></label>
        <label>{t('Foglio A4', 'A4 cut sheet')}<select value={sheet} onChange={event => setSheet(Number(event.target.value))}>{cutSheets.map(value => <option key={value.index} value={value.index}>{value.index} · {value.placements.length} {t('supporti', 'blanks')}</option>)}</select></label>
      </div></fieldset>
      <button disabled={pending || !canPrepare} onClick={prepare}>{t('Prepara anteprima (nessun taglio)', 'Prepare preview (no cutting)')}</button>
      {!canPrepare && <p>{t('Servono connessione e sessione verificate, recupero locale completato, progetto jig salvato non bloccato, foglio A4 e parametri validi.', 'A verified connection/session, completed local recovery, unlocked saved jig project, A4 cut sheet and valid settings are required.')}</p>}
      {plan?.payload && <div>
        <h3>{t('Piano immutabile', 'Immutable plan')} · r{plan.payload.revision} · A4 {plan.payload.cut_sheet}</h3>
        <p>{t('Progetto salvato', 'Saved project')}: <code>{plan.payload.project_id}</code> · {t('Dispositivo', 'Device')}: {plan.payload.device.name} · <code>{plan.payload.device.id}</code></p>
        <p>{t('Portautensile 1 · Tappetino 12 × 12', 'Holder 1 · 12 × 12 mat')} · {plan.payload.settings.tool} · {t('Velocità', 'Speed')}: {plan.payload.settings.speed} · {t('Forza', 'Force')}: {plan.payload.settings.force} · {t('Profondità', 'Depth')}: {plan.payload.settings.depth} · {t('Passaggi', 'Passes')}: {plan.payload.settings.passes}</p>
        <svg viewBox="0 0 210 297" width="315" height="445.5" role="img" aria-label={t('Tracciati reali del piano immutabile A4', 'Actual immutable A4 cut paths')} style={{ maxWidth: '100%', background: 'white', border: '1px solid #888' }}>{plan.payload.paths.map((path, index) => <polyline key={index} points={path.map(point => point.join(',')).join(' ')} fill="none" stroke="black" strokeWidth="0.25" />)}</svg>
        <p>{statuses[plan.status]} · {t('Scadenza', 'Expires')}: {plan.expires_at}{!prepared && ' · ' + t('Piano non avviabile: prepara una nuova anteprima.', 'Plan cannot start: prepare a new preview.')}</p>
        <p style={{ overflowWrap: 'anywhere' }}>SHA-256: <code>{plan.payload_sha256}</code></p>
        <label className="check"><input type="checkbox" checked={matLoaded} disabled={pending || !prepared || !canPrepare} onChange={event => setMatLoaded(event.target.checked)} />{t('Ho caricato manualmente il tappetino; ho verificato materiale, utensile 1, dispositivo, tutti i tracciati, parametri e hash di questo piano. Sono vicino alla Cameo.', 'I manually loaded the mat; I checked the material, holder 1 tool, device, all paths, settings and hash of this plan. I am beside the Cameo.')}</label>
        <button className="primary" disabled={pending || !prepared || !canPrepare || !matLoaded || attempted.current.has(plan.id)} onClick={start}>{t('Conferma questo piano e avvia una sola volta', 'Confirm this plan and start once')}</button>
        <button disabled={pending || plan.status !== 'prepared'} onClick={() => void run('preparing', async signal => { const cancelled = await cancelBrowserCut(plan.id, signal); record(cancelled); setPlan(null); setMatLoaded(false); })}>{t('Annulla piano non avviato', 'Cancel unstarted plan')}</button>
      </div>}
    </section>
    <section className="panel">
      <h2>{t('Cronologia e recupero browser', 'Browser history and recovery')}</h2>
      <p className="notice">{stopGuidance}</p>
      <p>{t('Il registro locale impedisce di riavviare lo stesso job anche dopo un refresh. Il recupero legge solo i tentativi di questo browser: annulla quelli preparati e registra come incerti quelli avviati. Non invia comandi, non riprende né ripete tagli. I job di altri browser restano solo visibili.', 'The local ledger prevents restarting the same job even after refresh. Recovery reads only this browser’s attempts: it cancels prepared jobs and records started ones as uncertain. It sends no commands and never resumes or repeats cuts. Other browsers’ jobs are only displayed.')}</p>
      {!recoveryReady && <p className="notice">{t('Completa il recupero del registro prima di collegare o preparare.', 'Complete ledger recovery before connecting or preparing.')}</p>}
      <div className="row wrap"><button disabled={pending} onClick={() => void run('recovering', async signal => { await recover(signal); const history = await listBrowserCuts(signal); if (!signal.aborted) setJobs(history); })}>{t('Riconcilia tentativi locali (nessun movimento)', 'Reconcile local attempts (no movement)')}</button><button disabled={pending} onClick={() => void run('recovering', async signal => { const history = await listBrowserCuts(signal); if (!signal.aborted) setJobs(history); })}>{t('Aggiorna cronologia', 'Refresh history')}</button></div>
      {localAttempts.length > 0 && <p>{t('Tentativi conservati nel registro locale', 'Attempts retained in the local ledger')}: {localAttempts.map(id => <code key={id} style={{ marginInlineEnd: '0.5em' }}>{id}</code>)}</p>}
      <ul>{jobs.map(job => <li key={job.id}>
        <strong>{t('Taglio', 'Cut')} · {statuses[job.status]}</strong><p><code>{job.id}</code> · {job.created_at} · {t('Sessione', 'Session')}: <code>{job.session_id}</code></p>
        <p>{job.device?.name} · {job.message}</p>{job.result && <p>{job.result.model} {job.result.firmware} {job.result.status}</p>}
        <p style={{ overflowWrap: 'anywhere' }}>SHA-256: <code>{job.payload_sha256}</code></p>
        {job.status === 'prepared' && <button disabled={pending} onClick={() => void run('preparing', async signal => { record(await cancelBrowserCut(job.id, signal)); if (plan?.id === job.id) { setPlan(null); setMatLoaded(false); } })}>{t('Annulla prima dell’avvio', 'Cancel before start')}</button>}
        {job.status === 'running' && <p>{t('Un annullamento software non ferma la macchina. Usa Pausa/Annulla fisici; se questo è un tuo tentativo locale interrotto, riconcilia il registro senza ripeterlo.', 'Software cancellation does not stop the machine. Use physical Pause/Cancel; if this is your interrupted local attempt, reconcile the ledger without repeating it.')}</p>}
      </li>)}</ul>
    </section>
  </div>;
}
