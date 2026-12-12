import { useCallback, useState } from 'react';
import { text, type Locale } from '../lib/i18n';
import type { LayoutResult, Project } from '../lib/model';
import BrowserCutter from './BrowserCutter';
import LocalBridge from './LocalBridge';

export default function Machines({ project, layout, locale, locked, onBusyChange }: { project: Project | null; layout: LayoutResult | null; locale: Locale; locked: boolean; onBusyChange?: (busy: boolean) => void }) {
  const [mode, setMode] = useState<'browser' | 'bridge'>('browser');
  const [busy, setBusy] = useState(false);
  const changeBusy = useCallback((value: boolean) => { setBusy(value); onBusyChange?.(value); }, [onBusyChange]);
  const t = (it: string, en: string) => text(locale, it, en);
  return <div>
    <section className="panel">
      <h2>{t('Collegamento Cameo 5', 'Cameo 5 connection')}</h2>
      <label>{t('Modalità di collegamento', 'Connection mode')}<select value={mode} disabled={busy} onChange={event => setMode(event.target.value as 'browser' | 'bridge')}>
        <option value="browser">{t('Bluetooth diretto nel browser (consigliato)', 'Direct browser Bluetooth (recommended)')}</option>
        <option value="bridge">{t('Bridge locale (alternativa opzionale)', 'Local bridge (optional fallback)')}</option>
      </select></label>
      {busy && <p role="status">{t('Attendi la conclusione oppure interrompi in sicurezza prima di cambiare modalità. Per fermare la macchina usa Pausa/Annulla fisici.', 'Finish or safely interrupt this operation before changing mode. Use physical Pause/Cancel to stop the machine.')}</p>}
    </section>
    {mode === 'browser' ? <BrowserCutter project={project} layout={layout} locale={locale} locked={locked} onBusyChange={changeBusy} /> : <LocalBridge project={project} layout={layout} locale={locale} locked={locked} />}
  </div>;
}
