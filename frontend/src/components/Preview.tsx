import { useEffect, useRef, useState } from 'react';
import { Stage, Layer, Rect, Image as KImage, Text, Line, Group } from 'react-konva';
import type { Asset, Card, LayerKey, Placement, Project, Rect as ModelRect, Sheet, SideKey, SourceCrop } from '../lib/model';
import { previewURL } from '../lib/model';
import type { Locale } from '../lib/i18n';
import { text } from '../lib/i18n';
import { registrationURL, useRegistrationProfiles, type RegistrationMark } from '../lib/registration';
import { useJigProfiles } from '../lib/jig';

function useImage(src: string) {
  const [image, setImage] = useState<HTMLImageElement>();
  useEffect(() => {
    setImage(undefined);
    if (!src) return;
    const img = new window.Image(); let active = true;
    img.onload = () => { if (active) setImage(img); };
    img.src = src;
    return () => { active = false; };
  }, [src]);
  return image;
}
function Artwork({ id, rect, fit, source = false, sourceCrop, sourceAsset, bleed = 0 }: { id: string; rect: ModelRect; fit: string; source?: boolean; sourceCrop?: SourceCrop; sourceAsset?: Asset; bleed?: number }) {
  const image = useImage(id ? previewURL(id) : '');
  const cropped = !!sourceCrop;
  if (!image || (source && !sourceCrop) || (cropped && (!sourceAsset || sourceCrop.x < 0 || sourceCrop.y < 0 || sourceCrop.width <= 0 || sourceCrop.height <= 0 || sourceCrop.x > sourceAsset.width - sourceCrop.width || sourceCrop.y > sourceAsset.height - sourceCrop.height))) return <Rect {...rect} fill="#ecebe5" />;
  // Preview rasters are downsampled. Cropped channels share the original artwork frame.
  const trim = cropped ? sourceCrop : { x: 0, y: 0, width: image.width, height: image.height };
  const factor = fit === 'fit' ? Math.min(rect.width / trim.width, rect.height / trim.height) : Math.max(rect.width / trim.width, rect.height / trim.height);
  const width = (cropped ? sourceAsset!.width : image.width) * factor;
  const height = (cropped ? sourceAsset!.height : image.height) * factor;
  const x = rect.x + (rect.width - trim.width * factor) / 2 - trim.x * factor;
  const y = rect.y + (rect.height - trim.height * factor) / 2 - trim.y * factor;
  const border = source ? bleed : 0;
  return <Group clipX={rect.x - border} clipY={rect.y - border} clipWidth={rect.width + border * 2} clipHeight={rect.height + border * 2}><Rect {...rect} fill="#ffffff" /><KImage image={image} x={x} y={y} width={width} height={height} /></Group>;
}
function ReferencePatch({ id, mark, layer, guides }: { id: string; mark: RegistrationMark; layer: LayerKey; guides: boolean }) {
  const image = useImage(layer === 'artwork' ? registrationURL(id, mark.file) : '');
  if (layer === 'varnish') return null;
  return <Group listening={false}>
    {layer === 'white' ? <Rect {...mark.rect} fill="#ffffff" /> : image && <KImage image={image} {...mark.rect} />}
    {guides && <Rect {...mark.rect} stroke="#6d7f86" strokeWidth={180} dash={[800, 600]} />}
  </Group>;
}
function CardShape({ project, assets, card, rect, side, layer, selected, select, guides }: { project: Project; assets: Asset[]; card: Card; rect: ModelRect; side: SideKey; layer: LayerKey; selected?: boolean; select?: () => void; guides: boolean }) {
  const settings = card[side];
  const artwork = settings.artwork || (side === 'back' ? project.default_back : '');
  const id = layer === 'artwork' ? artwork : settings[layer];
  const mode = layer === 'white' ? settings.white_mode : settings.varnish_mode;
  const bleed = project.geometry.bleed; const safe = project.geometry.safe;
  const source = settings.bleed_mode === 'source';
  const sourceAsset = assets.find(asset => asset.id === artwork);
  const imageProps = { rect, fit: settings.fit, source, sourceCrop: settings.source_crop, sourceAsset, bleed };
  return <Group onClick={select} onTap={select}>
    {guides && bleed > 0 && <Rect x={rect.x - bleed} y={rect.y - bleed} width={rect.width + bleed * 2} height={rect.height + bleed * 2} fill="#c79c6520" />}
    {layer === 'artwork' || mode === 'imported' ? <Artwork id={id} {...imageProps} /> : mode === 'alpha' ? <Artwork id={artwork} {...imageProps} /> : <Rect {...rect} fill={mode === 'full' ? '#ffffff' : '#343a3b'} />}
    {guides && bleed > 0 && <Rect x={rect.x - bleed} y={rect.y - bleed} width={rect.width + bleed * 2} height={rect.height + bleed * 2} stroke="#b57738" strokeWidth={250} dash={[1200, 900]} />}
    <Rect {...rect} cornerRadius={project.geometry.radius} stroke={selected ? '#28635a' : '#4a4b4a'} strokeWidth={selected ? 900 : 180} />
    {guides && safe > 0 && rect.width > safe * 2 && rect.height > safe * 2 && <Rect x={rect.x + safe} y={rect.y + safe} width={rect.width - safe * 2} height={rect.height - safe * 2} stroke="#348c9a" strokeWidth={220} dash={[1000, 1000]} cornerRadius={Math.max(0, project.geometry.radius - safe)} />}
  </Group>;
}
export default function Preview({ project, assets, sheet, card, side, layer, selected, onSelect, locale, guides = true }: { project: Project; assets: Asset[]; sheet?: Sheet; card?: Card; side: SideKey; layer: LayerKey; selected?: string; onSelect?: (id: string) => void; locale: Locale; guides?: boolean }) {
  const container = useRef<HTMLDivElement>(null); const [width, setWidth] = useState(600); const [zoom, setZoom] = useState(100);
  useEffect(() => { if (!container.current) return; const observer = new ResizeObserver(entries => setWidth(entries[0].contentRect.width)); observer.observe(container.current); return () => observer.disconnect(); }, []);
  const jig = !card && !!project.profile.jig;
  const { profiles: jigs, loading: jigLoading, error: jigError } = useJigProfiles(jig);
  const jigProfile = jigs.find(value => value.id === project.profile.jig);
  const showRegistration = !jig && !card && side === 'front' && !!project.profile.registration;
  const { profiles, loading: registrationLoading, error: registrationError } = useRegistrationProfiles(showRegistration);
  const registration = showRegistration ? profiles.find(profile => profile.id === project.profile.registration) : undefined;
  const pageWidth = card ? project.geometry.width + project.geometry.bleed * 2 + 16000 : project.profile.page_width;
  const pageHeight = card ? project.geometry.height + project.geometry.bleed * 2 + 16000 : project.profile.page_height;
  const padding = 32; const usableWidth = Math.max(100, Math.min(width - padding * 2, card ? 460 : 720));
  const scale = usableWidth / pageWidth * zoom / 100;
  const canvasWidth = pageWidth * scale + padding * 2; const canvasHeight = pageHeight * scale + padding * 2;
  const ticks = (length: number) => Array.from({ length: Math.floor(length / 10000) + 1 }, (_, index) => index * 10000);
  const cardRect: ModelRect = { x: 8000 + project.geometry.bleed, y: 8000 + project.geometry.bleed, width: project.geometry.width, height: project.geometry.height };
  return <div className="preview-shell" ref={container}><div className="preview-tools"><span>{card ? text(locale, 'Dettaglio carta', 'Card detail') : text(locale, 'Coordinate dal motore di impaginazione', 'Backend layout coordinates')}</span><label>{text(locale, 'Zoom', 'Zoom')} <select aria-label="Zoom" value={zoom} onChange={event => setZoom(Number(event.target.value))}>{[75, 100, 125, 150, 200].map(value => <option value={value} key={value}>{value}%</option>)}</select></label></div><div className="canvas-scroll" role="img" aria-label={text(locale, 'Anteprima geometrica: tratteggio oro = abbondanza, azzurro = area sicura. Le maschere sono sorgenti, non prove raster finali.', 'Geometry preview: gold dashed line = bleed, blue = safe area. Masks show sources, not final raster proofs.')}>
    <Stage width={canvasWidth} height={canvasHeight}><Layer listening={false}>
      <Rect x={padding} y={padding} width={pageWidth * scale} height={pageHeight * scale} fill="#ffffff" shadowColor="#17221c" shadowBlur={12} shadowOpacity={0.16} shadowOffsetY={3} />
      {!card && ticks(pageWidth).map(value => <Group key={'x' + value}><Line points={[padding + value * scale, padding - 7, padding + value * scale, padding - 2]} stroke="#777e78" /><Text x={padding + value * scale - 7} y={padding - 22} text={String(value / 1000)} fontSize={9} fill="#737a74" /></Group>)}
      {!card && ticks(pageHeight).map(value => <Group key={'y' + value}><Line points={[padding - 7, padding + value * scale, padding - 2, padding + value * scale]} stroke="#777e78" /><Text x={1} y={padding + value * scale - 5} text={String(value / 1000)} fontSize={9} fill="#737a74" /></Group>)}
    </Layer><Layer x={padding} y={padding} scaleX={scale} scaleY={scale}>
      {!card && !jig && <><Rect x={project.profile.margin} y={project.profile.margin} width={Math.max(0, pageWidth - project.profile.margin * 2)} height={Math.max(0, pageHeight - project.profile.margin * 2)} stroke="#a1aba2" strokeWidth={150} dash={[1800, 1000]} />{(project.profile.exclusions || []).map((rect, index) => <Group key={index}><Rect {...rect} fill="#ac39402a" stroke="#ac3940" strokeWidth={220} dash={[1000, 600]} /><Text x={rect.x + 1000} y={rect.y + 1000} text={text(locale, 'ESCLUSIONE', 'EXCLUSION')} fontSize={2000} fill="#ac3940" /></Group>)}</>}
      {jigProfile && <Group listening={false}><Text x={1500} y={3000} text={text(locale, 'TOP · LATO INCAVI CIRCOLARI · SINISTRA / BASSO', 'TOP · CIRCULAR FINGER-NOTCH SIDE · LEFT / BOTTOM')} fontSize={3200} fill="#28635a" />{jigProfile.pockets.map((pocket, index) => <Group key={index}><Rect {...pocket} stroke="#28635a" strokeWidth={500} fill="#d7e5df" /><Text x={pocket.x + 1500} y={pocket.y + 35000} width={pocket.width - 3000} text={text(locale, 'Tasca', 'Slot') + ' ' + (index + 1) + (sheet?.placements.some(value => value.slot === index) ? '' : '\n' + text(locale, 'VUOTA', 'EMPTY'))} align="center" fontSize={4000} fill="#28635a" /></Group>)}</Group>}
      {card ? <CardShape project={project} assets={assets} card={card} rect={cardRect} side={side} layer={layer} guides={guides} /> : (sheet?.placements || []).map((placement: Placement) => { const placedCard = project.cards.find(value => value.id === placement.card_id); return placedCard ? <CardShape key={placement.slot + '-' + placement.card_id + '-' + placement.copy} project={project} assets={assets} card={placedCard} rect={placement[side]} side={side} layer={layer} selected={selected === placedCard.id} select={() => onSelect?.(placedCard.id)} guides={guides} /> : null; })}
      {jigProfile && jigProfile.pockets.map((pocket, index) => <Text key={'slot-' + index} x={pocket.x} y={pocket.y + pocket.height + 600} width={pocket.width} text={text(locale, 'Tasca', 'Slot') + ' ' + (index + 1)} align="center" fontSize={2400} fill="#28635a" listening={false} />)}
      {registration?.marks.map(mark => <ReferencePatch key={registration.id + '/' + mark.file} id={registration.id} mark={mark} layer={layer} guides={guides} />)}
    </Layer></Stage>
  </div><div className="preview-caption"><span><i className="legend bleed" />{text(locale, 'Ingombro abbondanza dichiarata', 'Declared bleed footprint')}</span><span><i className="legend safe" />{text(locale, 'Area sicura', 'Safe area')}</span><span>{(pageWidth / 1000).toLocaleString(locale)} × {(pageHeight / 1000).toLocaleString(locale)} mm</span></div>
  {jig && <p className="fine-print">{text(locale, 'Guide di carico, non stampate né tagliate. TOP indica il lato degli incavi circolari. Gira le singole carte nella stessa tasca.', 'Loading guides, not printed or cut. TOP marks the circular finger-notch side. Flip individual cards in the same pocket.')}</p>}
  {jig && project.geometry.bleed > 0 && <p className="fine-print">{text(locale, 'L’abbondanza spruzza fuori dalla carta e sporca il jig. I controlli geometrici non verificano la distanza fisica dalla testina o la compatibilità hardware.', 'Bleed oversprays the card and soils the jig. Geometric checks do not verify physical head clearance or hardware compatibility.')}</p>}
  {jig && jigLoading && <p role="status">{text(locale, 'Caricamento tasche…', 'Loading pockets…')}</p>}
  {jig && (jigError || (!jigLoading && !jigProfile)) && <p role="alert">{text(locale, 'Profilo dima non disponibile.', 'Jig profile unavailable.')} {jigError}</p>}
  {showRegistration && <p className="fine-print">{text(locale, 'Riferimento solo fronte: colore raster originale, intere toppe bianche nel bianco, nessun crocino nella vernice. Posizioni fisse indipendenti dagli offset; eventuali contorni tratteggiati sono guide delle toppe, non zone Studio verificate.', 'Front-only reference: original raster color, full white patches in white, no marks in varnish. Fixed positions independent of offsets; dashed patch outlines are guides, not verified Studio zones.')}</p>}
  {showRegistration && registrationLoading && <p className="fine-print" role="status">{text(locale, 'Caricamento riferimento…', 'Loading reference…')}</p>}
  {showRegistration && (registrationError || (!registrationLoading && !registration)) && <p className="fine-print" role="alert">{text(locale, 'Riferimento non disponibile: i crocini non possono essere mostrati.', 'Reference unavailable: marks cannot be shown.')} {registrationError}</p>}
  <p className="fine-print">{text(locale, 'Anteprima di posizione e sorgenti, non prova raster finale o prova colore. In modalità sorgente, il rettangolo di taglio usa i pixel dell’originale orientato e tutti i canali condividono la stessa trasformazione; si mostrano solo i pixel disponibili entro l’abbondanza dichiarata. Abbondanza generata, inversione e composizione delle maschere sono applicate dal server nell’esportazione.', 'Position and source preview, not a final raster or color proof. In source mode the trim rectangle uses oriented original pixels and every channel shares the same transform; only available pixels within the declared bleed are shown. Generated bleed, inversion and mask composition are applied server-side during export.')}</p></div>;
}
