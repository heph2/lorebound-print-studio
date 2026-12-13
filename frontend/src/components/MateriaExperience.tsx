import { SoundProvider, useSound } from '@bruceblay/materia-ui';
import { createContext, useCallback, useContext, useEffect, useId, useMemo, useState, type ReactNode } from 'react';

const PALETTES = ['classic', 'mako', 'crimson', 'amethyst', 'midnight', 'gold'] as const;
type Palette = (typeof PALETTES)[number];
const PALETTE_KEY = 'lorebound-materia-palette';
const SOUND_KEY = 'lorebound-materia-sound';

const PaletteContext = createContext<{ palette: Palette; setPalette: (palette: Palette) => void } | null>(null);

function isPalette(value: string | null): value is Palette {
  return PALETTES.some((palette) => palette === value);
}

function applyPalette(palette: Palette) {
  // Classic Blue is the upstream :root default, not a separate preset selector.
  if (palette === 'classic') delete document.documentElement.dataset.makoTheme;
  else document.documentElement.dataset.makoTheme = palette;
  document.documentElement.style.colorScheme = 'dark';
}

function storePreference(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Preferences still work when browser storage is unavailable.
  }
}

const CONTROL_SELECTOR = 'button, a[href], select, input[type="checkbox"], input[type="radio"], input[type="button"], input[type="submit"], input[type="reset"]';

function controlAt(target: EventTarget | null): HTMLElement | null {
  if (!(target instanceof Element)) return null;
  const control = target.closest<HTMLElement>(CONTROL_SELECTOR);
  if (!control || control.matches(':disabled') || control.closest('[aria-disabled="true"], [inert], [data-materia-sound="off"]')) return null;
  return control;
}

function NativeInteractionSounds() {
  const { play } = useSound();

  useEffect(() => {
    const onPointerOver = (event: PointerEvent) => {
      if (!event.isTrusted || event.pointerType !== 'mouse') return;
      const control = controlAt(event.target);
      if (!control || controlAt(event.relatedTarget) === control) return;
      play('cursor');
    };
    const onFocus = (event: FocusEvent) => {
      if (!event.isTrusted) return;
      const control = controlAt(event.target);
      if (control?.matches(':focus-visible')) play('cursor');
    };
    const onClick = (event: MouseEvent) => {
      if (!event.isTrusted || event.defaultPrevented) return;
      const control = controlAt(event.target);
      if (!control || control.dataset.materiaSound === 'manual') return;
      // Native checked/select state is announced once by change, not by click too.
      if (control instanceof HTMLSelectElement || (control instanceof HTMLInputElement && ['checkbox', 'radio'].includes(control.type))) return;
      if (control.dataset.materiaSound === 'cancel' || (control instanceof HTMLButtonElement && control.type === 'reset') || (control instanceof HTMLInputElement && control.type === 'reset')) {
        play('cancel');
      } else if (control.hasAttribute('aria-pressed')) {
        play(control.getAttribute('aria-pressed') === 'true' ? 'toggleOff' : 'toggleOn');
      } else {
        play('confirm');
      }
    };
    const onChange = (event: Event) => {
      if (!event.isTrusted) return;
      const control = controlAt(event.target);
      if (!control || control.dataset.materiaSound === 'manual') return;
      if (control instanceof HTMLInputElement && ['checkbox', 'radio'].includes(control.type)) {
        play(control.checked ? 'toggleOn' : 'toggleOff');
      } else if (control instanceof HTMLSelectElement) {
        play('confirm');
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.isTrusted && event.key === 'Escape' && !event.repeat && !event.isComposing && !event.defaultPrevented) play('cancel');
    };
    document.addEventListener('pointerover', onPointerOver, true);
    document.addEventListener('focusin', onFocus, true);
    document.addEventListener('click', onClick, true);
    document.addEventListener('change', onChange, true);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerover', onPointerOver, true);
      document.removeEventListener('focusin', onFocus, true);
      document.removeEventListener('click', onClick, true);
      document.removeEventListener('change', onChange, true);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [play]);

  return null;
}

export default function MateriaExperience({ children }: { children: ReactNode }) {
  const [palette, updatePalette] = useState<Palette>('classic');
  const [enabled, updateEnabled] = useState(true);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    let savedPalette: Palette = 'classic';
    let savedEnabled = true;
    try {
      const storedPalette = localStorage.getItem(PALETTE_KEY);
      if (isPalette(storedPalette)) savedPalette = storedPalette;
      savedEnabled = localStorage.getItem(SOUND_KEY) !== 'muted';
    } catch {
      // Default to the original blue palette and enabled audio without storage.
    }
    updatePalette(savedPalette);
    updateEnabled(savedEnabled);
    applyPalette(savedPalette);
    setReady(true);
  }, []);

  const setPalette = useCallback((next: Palette) => {
    updatePalette(next);
    applyPalette(next);
    storePreference(PALETTE_KEY, next);
  }, []);
  const setEnabled = useCallback((next: boolean) => {
    updateEnabled(next);
    storePreference(SOUND_KEY, next ? 'enabled' : 'muted');
  }, []);
  const paletteContext = useMemo(() => ({ palette, setPalette }), [palette, setPalette]);

  return (
    <PaletteContext.Provider value={paletteContext}>
      {/* The upstream provider owns decoding, first-gesture resume and autoplay handling. */}
      <SoundProvider enabled={ready && enabled} onEnabledChange={setEnabled} autoCursorSound={false}>
        <NativeInteractionSounds />
        {children}
      </SoundProvider>
    </PaletteContext.Provider>
  );
}

export function MateriaPreferences({ locale }: { locale: 'it' | 'en' }) {
  const preferences = useContext(PaletteContext);
  const { enabled, setEnabled, play } = useSound();
  const selectId = useId();
  if (!preferences) throw new Error('MateriaPreferences requires MateriaExperience.');
  const { palette, setPalette } = preferences;
  const italian = locale === 'it';
  const names = italian
    ? ['Blu classico', 'Verde Mako', 'Cremisi Shinra', 'Viola Midgar', 'Notte', 'Gold Saucer']
    : ['Classic Blue', 'Mako Green', 'Shinra Crimson', 'Midgar Purple', 'Midnight Dark', 'Gold Saucer'];
  const toggleSound = () => {
    if (enabled) {
      play('toggleOff');
      setEnabled(false);
    } else {
      // setEnabled updates the upstream playback ref synchronously, inside this gesture.
      setEnabled(true);
      play('toggleOn');
    }
  };

  return (
    <div className="materia-preferences">
      <label htmlFor={selectId}>{italian ? 'Colore finestre' : 'Window color'}</label>
      <select id={selectId} value={palette} onChange={(event) => {
        if (isPalette(event.target.value)) setPalette(event.target.value);
      }}>
        {PALETTES.map((value, index) => <option key={value} value={value}>{names[index]}</option>)}
      </select>
      <button
        type="button"
        data-materia-sound="manual"
        aria-pressed={enabled}
        aria-label={italian ? (enabled ? 'Disattiva suoni' : 'Attiva suoni') : (enabled ? 'Mute sounds' : 'Unmute sounds')}
        onClick={toggleSound}
      >
        {italian ? `Suoni: ${enabled ? 'attivi' : 'disattivati'}` : `Sound: ${enabled ? 'on' : 'muted'}`}
      </button>
    </div>
  );
}
