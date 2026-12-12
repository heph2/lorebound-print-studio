import { useEffect, useRef, useState } from 'react';
import { api, errorMessage } from '../lib/api';
import { text, type Locale } from '../lib/i18n';
import type { LayoutResult, Project } from '../lib/model';
import { bridgeURL, cutJobURL, post, sameDevice, type Bridge, type CutJob, type CutSettings, type CutStatus, type Device, type Transport } from '../lib/bridge';

export default function LocalBridge({ project, layout, locale, locked }: { project: Project | null; layout: LayoutResult | null; locale: Locale; locked: boolean }) {
  const t = (it: string, en: string) => text(locale, it, en);
  const [bridges, setBridges] = useState<Bridge[]>([]);
  const [bridgeId, setBridgeId] = useState('');
  const [jobs, setJobs] = useState<CutJob[]>([]);
  const [name, setName] = useState('');
  const [secret, setSecret] = useState<{ id: string; token: string } | null>(null);
  const [revoke, setRevoke] = useState(false);
  const [device, setDevice] = useState<Device | null>(null);
  const [transport, setTransport] = useState<Transport>('ble');
  const [settings, setSettings] = useState<CutSettings>({ speed: 1, force: 1, depth: 0, passes: 1, tool: 'autoblade', mat: 'cameo_12x12' });
  const [sheet, setSheet] = useState(1);
  const [plan, setPlan] = useState<CutJob | null>(null);
  const [checked, setChecked] = useState(false);
  const [error, setError] = useState('');
  const [pending, setPending] = useState(false);
  const gate = useRef(false);
  const context = JSON.stringify([project?.id, project?.revision, bridgeId, device, settings, sheet]);
  const currentContext = useRef(context); currentContext.current = context;
  const planContext = useRef('');
  const attempted = useRef(new Set<string>());
  const bridge = bridges.find(value => value.id === bridgeId && !value.revoked);
  const statuses: Record<CutStatus, string> = { prepared: t('Preparato', 'Prepared'), queued: t('In coda', 'Queued'), claimed: t('Preso in carico', 'Claimed'), running: t('In esecuzione', 'Running'), completed: t('Completato', 'Completed'), failed: t('Fallito', 'Failed'), uncertain: t('Esito incerto', 'Uncertain'), cancelled: t('Annullato', 'Cancelled'), expired: t('Scaduto', 'Expired') };
  useEffect(() => { setPlan(null); setChecked(false); }, [context]);
  useEffect(() => { setDevice(null); setJobs([]); setRevoke(false); }, [bridgeId]);
  useEffect(() => { setSheet(1); }, [project?.id, project?.revision]);
  useEffect(() => {
    const controller = new AbortController(); let timer: number;
    const poll = async () => {
      try {
        const [values, history] = await Promise.all([api<Bridge[]>('/api/bridges', { signal: controller.signal }), bridgeId ? api<CutJob[]>(bridgeURL(bridgeId) + '/jobs', { signal: controller.signal }) : Promise.resolve([])]);
        if (controller.signal.aborted) return;
        setBridges(values); setJobs(history);
        setPlan(previous => previous ? history.find(value => value.id === previous.id) || previous : null);
      } catch (reason) { if (!controller.signal.aborted) setError(errorMessage(reason)); }
      if (!controller.signal.aborted) timer = window.setTimeout(poll, 3000);
    };
    void poll();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [bridgeId]);
  const run = async (action: () => Promise<void>) => {
    if (gate.current) return;
    gate.current = true; setPending(true); setError('');
    try { await action(); } catch (reason) { setError(errorMessage(reason)); }
    finally { gate.current = false; setPending(false); }
  };
  const record = (job: CutJob) => { setJobs(previous => [job, ...previous.filter(value => value.id !== job.id)]); setPlan(previous => previous?.id === job.id ? job : previous); };
  const devices = Array.from(new Map(jobs.filter(job => job.kind === 'scan' && job.status === 'completed').flatMap(job => job.result?.devices || []).map(value => [value.transport + ':' + value.id, value])).values());
  const probe = jobs.find(job => job.kind === 'probe' && sameDevice(job.device, device));
  const validSettings = Number.isInteger(settings.speed) && settings.speed >= 1 && settings.speed <= 10 && Number.isInteger(settings.force) && settings.force >= 1 && settings.force <= 33 && Number.isInteger(settings.depth) && settings.depth >= 0 && settings.depth <= 10 && Number.isInteger(settings.passes) && settings.passes >= 1 && settings.passes <= 10 && (settings.tool !== 'pen' || settings.depth === 0);
  const canPrepare = !!bridge?.online && sameDevice(bridge.device, device) && probe?.status === 'completed' && validSettings && !locked;
  const ready = canPrepare && !!bridge?.armed;
  const cutSheets = layout?.cut_sheets || [];
  const prepared = plan?.status === 'prepared' && planContext.current === context;
  const cancel = async (job: CutJob) => {
    if (job.status !== 'prepared' && job.status !== 'queued') return;
    await run(async () => { const result = await post<CutJob>(cutJobURL(job.id) + '/cancel', {}); record(result); });
  };
  return <div>
    <section className="panel">
      <h2>{t('Bridge locale Cameo 5', 'Cameo 5 local bridge')}</h2>
      <p>{t('Il browser usa solo questo server. Il client locale si collega in uscita tramite Cloudflare Access; nessuna eccezione Access o token di servizio. O1 resta manuale: esporta i PNG e caricali in xTool Studio.', 'The browser uses only this server. The local client connects outbound through Cloudflare Access; no Access bypass or service token. O1 remains manual: export PNGs and load them in xTool Studio.')}</p>
      {error && <div className="notice error" role="alert">{error}</div>}
      <form className="row wrap" onSubmit={event => { event.preventDefault(); void run(async () => { const result = await post<{ bridge: Bridge; token: string }>('/api/bridges', { name: name.trim() }); setSecret({ id: result.bridge.id, token: result.token }); setBridges(previous => [...previous, result.bridge]); setBridgeId(result.bridge.id); setName(''); }); }}>
        <label>{t('Nome bridge', 'Bridge name')}<input value={name} maxLength={200} required onChange={event => setName(event.target.value)} /></label>
        <button disabled={pending || !name.trim()}>{t('Crea e associa', 'Create and pair')}</button>
      </form>
      {secret && <div className="notice">
        <strong>{t('Token mostrato una sola volta', 'Token shown once')}</strong>
        <p><code style={{ overflowWrap: 'anywhere' }}>{secret.token}</code></p>
        <p>{t('Sul computer locale esegui il comando seguente e incolla il token solo nel prompt privato. Non inserirlo negli argomenti, negli URL o nello storage del browser. Il client salva la configurazione con permessi 0600. Usa la tua sessione Cloudflare Access autorizzata.', 'On the local computer run the following command and paste the token only into the private prompt. Do not put it in arguments, URLs or browser storage. The client saves configuration with mode 0600. Use your authorized Cloudflare Access session.')}</p>
        <pre style={{ whiteSpace: 'pre-wrap' }}>{`lbstudio-bridge pair --url ${window.location.origin} --bridge-id ${secret.id}${window.location.hostname === 'studio.lorebound.shop' ? ' --cloudflared' : ''}`}</pre>
        <p><a href="https://github.com/heph2/lorebound-print-studio/blob/main/docs/silhouette-bridge.md" target="_blank" rel="noreferrer">{t('Installazione e autenticazione del bridge', 'Bridge installation and authentication')}</a></p>
        <button onClick={() => setSecret(null)}>{t('Nascondi definitivamente', 'Hide permanently')}</button>
      </div>}
      <label>{t('Bridge', 'Bridge')}<select value={bridgeId} disabled={pending} onChange={event => setBridgeId(event.target.value)}><option value="">{t('Seleziona un bridge', 'Select a bridge')}</option>{bridges.filter(value => !value.revoked).map(value => <option key={value.id} value={value.id}>{value.name}</option>)}</select></label>
      {bridge && <><p role="status">{bridge.online ? t('Online', 'Online') : t('Offline', 'Offline')} · {bridge.armed ? t('Armato', 'Armed') : t('Non armato', 'Unarmed')} · {t('Dispositivo del client', 'Client device')}: {bridge.device ? `${bridge.device.name} (${bridge.device.transport}: ${bridge.device.id})` : '—'}</p><p>{t('Ultimo contatto', 'Last seen')}: {bridge.last_seen || '—'}</p><label className="check"><input type="checkbox" checked={revoke} onChange={event => setRevoke(event.target.checked)} />{t('Confermo la revoca: annulla solo i job non presi in carico, non ferma la macchina.', 'Confirm revocation: cancels only undispatched jobs, not the physical machine.')}</label><button disabled={pending || !revoke} onClick={() => void run(async () => { await api(bridgeURL(bridge.id), { method: 'DELETE' }); setSecret(null); setBridgeId(''); setBridges(previous => previous.filter(value => value.id !== bridge.id)); })}>{t('Revoca bridge', 'Revoke bridge')}</button></>}
    </section>
    {bridge && <><section className="panel"><h2>{t('Scopri e verifica il dispositivo', 'Discover and probe device')}</h2><p>{t('Avvia il client con run (sola lettura). Scansione BLE consigliata; RFCOMM è opzionale e richiede associazione locale. Seleziona un risultato prima di verificare. La verifica apre una connessione e può inizializzare/reimpostare la sessione BLE; non taglia.', 'Start the client with run (read-only). BLE scanning is preferred; optional RFCOMM requires local pairing. Select a result before probing. Probe connects and may initialize/reset a BLE session; it does not cut.')}</p><div className="row wrap"><label>{t('Trasporto', 'Transport')}<select value={transport} onChange={event => setTransport(event.target.value as Transport)}><option value="ble">Bluetooth LE</option><option value="bluetooth">Bluetooth RFCOMM</option></select></label><button disabled={pending || !bridge.online} onClick={() => void run(async () => record(await post<CutJob>(bridgeURL(bridge.id) + '/scan', { transport })))}>{t('Scansiona', 'Scan')}</button></div><label>{t('Risultato selezionato', 'Selected result')}<select value={device ? device.transport + ':' + device.id : ''} disabled={pending} onChange={event => setDevice(devices.find(value => value.transport + ':' + value.id === event.target.value) || null)}><option value="">{t('Seleziona esplicitamente', 'Select explicitly')}</option>{devices.map(value => <option key={value.transport + ':' + value.id} value={value.transport + ':' + value.id}>{value.name} · {value.transport} · {value.id}</option>)}</select></label><button disabled={pending || !device || !bridge.online} onClick={() => void run(async () => record(await post<CutJob>(bridgeURL(bridge.id) + '/probe', { device })))}>{t('Verifica modello e firmware', 'Probe model and firmware')}</button>{probe && <p>{statuses[probe.status]} · {probe.result?.model} · {probe.result?.firmware} · {probe.result?.status}</p>}</section>
    <section className="panel"><h2>{t('Pretaglio A4 per jig', 'A4 jig pre-cut')}</h2><p>{t('Solo Cameo 5 verificata, portautensile 1 e tappetino 12 × 12. Esegui una prova materiale: questi valori non sono preset di produzione. Carica manualmente il tappetino. Non aprire Silhouette Studio contemporaneamente.', 'Verified Cameo 5 only, holder 1 and 12 × 12 mat. Perform a material test: these values are not production presets. Load the mat manually. Do not connect Silhouette Studio concurrently.')}</p><p>{t('Dopo la verifica seleziona lo stesso identificatore e trasporto nel client, poi avvia run --allow-cut --arm-seconds 300. L’armamento scade e non persiste al riavvio.', 'After probing select the same identifier and transport in the client, then start run --allow-cut --arm-seconds 300. Arming expires and does not persist across restart.')}</p>
      {!project?.profile.jig && <p className="notice">{t('Apri un progetto jig per preparare il taglio.', 'Open a jig project to prepare a cut.')}</p>}
      <fieldset disabled={pending}><legend>{t('Parametri da verificare sul materiale', 'Material test settings')}</legend><div className="row wrap">{(['speed', 'force', 'depth', 'passes'] as const).map(key => <label key={key}>{({ speed: t('Velocità', 'Speed'), force: t('Forza', 'Force'), depth: t('Profondità', 'Depth'), passes: t('Passaggi', 'Passes') })[key]}<input type="number" min={key === 'depth' ? 0 : 1} max={key === 'force' ? 33 : 10} step={1} value={settings[key]} disabled={key === 'depth' && settings.tool === 'pen'} onChange={event => setSettings(previous => ({ ...previous, [key]: Number(event.target.value) }))} /></label>)}<label>{t('Utensile', 'Tool')}<select value={settings.tool} onChange={event => setSettings(previous => ({ ...previous, tool: event.target.value as CutSettings['tool'], depth: event.target.value === 'pen' ? 0 : previous.depth }))}><option value="autoblade">AutoBlade</option><option value="pen">{t('Penna', 'Pen')}</option></select></label><label>{t('Foglio A4', 'A4 cut sheet')}<select value={sheet} onChange={event => setSheet(Number(event.target.value))}>{cutSheets.map(value => <option key={value.index} value={value.index}>{value.index} · {value.placements.length} {t('supporti', 'blanks')}</option>)}</select></label></div></fieldset>
      <button disabled={pending || !canPrepare || !project?.profile.jig || !cutSheets.some(value => value.index === sheet)} onClick={() => void run(async () => { if (!project || !device) return; const snapshot = currentContext.current; const result = await post<CutJob>(bridgeURL(bridge.id) + '/prepare', { project_id: project.id, revision: project.revision, cut_sheet: sheet, device, settings }); record(result); if (currentContext.current === snapshot) { planContext.current = snapshot; setPlan(result); setChecked(false); } })}>{t('Prepara anteprima (nessun taglio)', 'Prepare preview (no cutting)')}</button>
      {!canPrepare && <p>{t('L’anteprima richiede bridge online, stesso dispositivo nel client, verifica completata e parametri validi.', 'Preview requires an online bridge, matching client device, completed probe and valid settings.')}</p>}
      {!bridge.armed && <p>{t('Bridge non armato: puoi esaminare il piano, ma non avviare un taglio. Abilita il taglio dalla CLI locale solo quando sei vicino alla macchina.', 'Bridge is unarmed: you can inspect a plan but cannot start cutting. Enable cutting in the local CLI only when you are near the machine.')}</p>}
      {plan?.payload && <div><h3>{t('Piano immutabile', 'Immutable plan')} · r{plan.payload.revision} · A4 {plan.payload.cut_sheet}</h3><svg viewBox="0 0 210 297" width="315" height="445.5" role="img" aria-label={t('Tracciati reali del pretaglio A4', 'Actual A4 pre-cut paths')} style={{ maxWidth: '100%', background: 'white', border: '1px solid #888' }}>{plan.payload.paths.map((path, index) => <polyline key={index} points={path.map(point => point.join(',')).join(' ')} fill="none" stroke="black" strokeWidth="0.25" />)}</svg><p>{statuses[plan.status]} · {t('Scadenza', 'Expires')}: {plan.expires_at}</p><p style={{ overflowWrap: 'anywhere' }}>SHA-256: <code>{plan.payload_sha256}</code></p><label className="check"><input type="checkbox" checked={checked} disabled={!prepared || pending} onChange={event => setChecked(event.target.checked)} />{t('Tappetino caricato; dispositivo, utensile e parametri verificati. Confermo questo piano e il suo hash.', 'Mat loaded; device, tool and settings checked. I confirm this plan and its hash.')}</label><button className="primary" disabled={pending || !prepared || !checked || !ready || attempted.current.has(plan.id) || Date.parse(plan.expires_at) <= Date.now()} onClick={() => void run(async () => { if (!plan || attempted.current.has(plan.id)) return; attempted.current.add(plan.id); setChecked(false); record(await post<CutJob>(cutJobURL(plan.id) + '/confirm', { payload_sha256: plan.payload_sha256, confirm: true })); })}>{t('Conferma e avvia taglio', 'Confirm and start cutting')}</button></div>}
    </section><section className="panel"><h2>{t('Job del bridge', 'Bridge jobs')}</h2><p>{t('Per fermare un taglio preso in carico/in corso usa i pulsanti fisici Pausa/Annulla della macchina. Revoca, chiusura del browser e Ctrl-C non fermano i comandi già inviati. Esito incerto: ispeziona la macchina, non ripetere automaticamente.', 'To stop a claimed/running cut use the machine’s physical Pause/Cancel buttons. Revocation, closing the browser and Ctrl-C do not stop buffered commands. Uncertain outcome: inspect the machine, never automatically repeat.')}</p><ul>{jobs.map(job => <li key={job.id}><strong>{job.kind === 'scan' ? t('Scansione', 'Scan') : job.kind === 'probe' ? t('Verifica', 'Probe') : t('Taglio', 'Cut')} · {statuses[job.status]}</strong><p><code>{job.id}</code> · {job.created_at}</p><p>{job.message}</p>{job.result && <p>{job.result.model} {job.result.firmware} {job.result.status}</p>}{['prepared', 'queued'].includes(job.status) && <button disabled={pending} onClick={() => cancel(job)}>{t('Annulla prima della presa in carico', 'Cancel before claim')}</button>}</li>)}</ul></section></>}
  </div>;
}
