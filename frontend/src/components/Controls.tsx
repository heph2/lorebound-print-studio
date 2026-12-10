import { useEffect, useState, type ReactNode } from 'react';
import type { Asset } from '../lib/model';
import { previewURL } from '../lib/model';
import type { Labels, Locale } from '../lib/i18n';
import { text } from '../lib/i18n';

export function Field({ label, value, onCommit, type = 'text', min, max, step = 1, multiline = false }: { label: string; value: string | number; onCommit: (value: string) => void; type?: string; min?: number; max?: number; step?: number; multiline?: boolean }) {
  const [draft, setDraft] = useState(String(value));
  useEffect(() => setDraft(String(value)), [value]);
  const commit = (element: HTMLInputElement | HTMLTextAreaElement) => {
    if (!element.checkValidity()) { element.reportValidity(); return; }
    if (draft !== String(value)) onCommit(draft);
  };
  return <label className="field"><span>{label}</span>{multiline ? <textarea value={draft} onChange={event => setDraft(event.target.value)} onBlur={event => commit(event.currentTarget)} rows={4} /> : <input type={type} value={draft} min={min} max={max} step={step} required onChange={event => setDraft(event.target.value)} onBlur={event => commit(event.currentTarget)} onKeyDown={event => { if (event.key === 'Enter') event.currentTarget.blur(); }} />}</label>;
}
export function Select({ label, value, onChange, children }: { label: string; value: string | number; onChange: (value: string) => void; children: ReactNode }) { return <label className="field"><span>{label}</span><select value={value} onChange={event => onChange(event.target.value)}>{children}</select></label>; }
export function MM({ label, value, onChange, signed = false, min }: { label: string; value: number; onChange: (value: number) => void; signed?: boolean; min?: number }) { return <Field label={label + ' (mm)'} value={value / 1000} type="number" step={0.001} min={min ?? (signed ? undefined : 0)} onCommit={value => onChange(Math.round(Number(value) * 1000))} />; }
export function Upload({ label, onFiles, multiple = false, zip = false, disabled = false }: { label: string; onFiles: (files: File[]) => void; multiple?: boolean; zip?: boolean; disabled?: boolean }) { return <label className={'upload-button' + (disabled ? ' disabled' : '')}><span>{label}</span><input type="file" disabled={disabled} multiple={multiple} accept={zip ? '.png,.jpg,.jpeg,.webp,.tif,.tiff,.zip' : '.png,.jpg,.jpeg,.webp,.tif,.tiff'} onChange={event => { const files = Array.from(event.target.files || []); event.target.value = ''; if (files.length) onFiles(files); }} /></label>; }
export function AssetPicker({ label, value, assets, onChange, onUpload, locale, labels }: { label: string; value: string; assets: Asset[]; onChange: (value: string) => void; onUpload: (files: File[]) => void; locale: Locale; labels: Labels }) {
  return <div className="asset-picker"><div className="asset-thumb">{value ? <img src={previewURL(value)} alt={label} loading="lazy" /> : <span aria-hidden="true">＋</span>}</div><div className="asset-controls"><Select label={label} value={value || ''} onChange={onChange}><option value="">{text(locale, 'Nessuna / predefinito', 'None / default')}</option>{assets.map(asset => <option key={asset.id} value={asset.id}>{asset.name} · {asset.width} × {asset.height}</option>)}</Select><div className="row"><Upload label={text(locale, 'Carica immagine', 'Upload image')} onFiles={onUpload} />{value && <button className="text-button" type="button" onClick={() => onChange('')}>{labels.remove}</button>}</div></div></div>;
}
