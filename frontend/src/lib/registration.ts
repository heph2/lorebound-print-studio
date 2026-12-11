import { useEffect, useState } from 'react';
import { api, errorMessage } from './api';
import type { Rect } from './model';

export interface RegistrationMark { file: string; rect: Rect }
export interface RegistrationProfile {
  id: string;
  name: string;
  page_width: number;
  page_height: number;
  source_sha256: string;
  source_filename: string;
  media_box_points: number[];
  hardware_verified: boolean;
  exclusion_zones_verified: boolean;
  side: 'front';
  marks: RegistrationMark[];
}

export const registrationURL = (id: string, file: string) => '/api/registration-profiles/' + encodeURIComponent(id) + '/' + encodeURIComponent(file);
let catalog: Promise<RegistrationProfile[]> | undefined;
function loadCatalog() {
  catalog ??= api<RegistrationProfile[]>('/api/registration-profiles').catch(error => { catalog = undefined; throw error; });
  return catalog;
}

export function useRegistrationProfiles(enabled = true) {
  const [profiles, setProfiles] = useState<RegistrationProfile[]>([]);
  const [loading, setLoading] = useState(enabled);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!enabled) { setLoading(false); return; }
    let active = true;
    setLoading(true);
    setError('');
    loadCatalog().then(values => { if (active) setProfiles(values); }).catch(reason => { if (active) setError(errorMessage(reason)); }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [enabled]);
  return { profiles, loading, error };
}
