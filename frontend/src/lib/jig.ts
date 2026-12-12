import { useEffect, useState } from 'react';
import { api, errorMessage } from './api';
import type { Rect } from './model';

export interface JigProfile {
  id: string; name: string; version: number; page_width: number; page_height: number;
  card_width: number; card_height: number; pocket_depth: number; stock_thickness: number;
  insert_thickness: number; pockets: Rect[]; source_sha256: string; hardware_verified: boolean;
}
let catalog: Promise<JigProfile[]> | undefined;
export function useJigProfiles(enabled = true) {
  const [profiles, setProfiles] = useState<JigProfile[]>([]);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!enabled) { setLoading(false); return; }
    let active = true;
    setLoading(true); setError('');
    catalog ??= api<JigProfile[]>('/api/jig-profiles').catch(reason => { catalog = undefined; throw reason; });
    catalog.then(values => { if (active) setProfiles(values); }).catch(reason => { if (active) setError(errorMessage(reason)); }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [enabled]);
  return { profiles, loading, error };
}
