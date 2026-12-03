// pattern: Imperative Shell

import {useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode} from 'react';
import {Minus, Plus} from 'lucide-react';
import styles from '../../styles/workbench.module.css';

const MIN_SCALE = 0.4;
const MAX_SCALE = 2;
const BUTTON_FACTOR = 1.2;
const WHEEL_SENSITIVITY = 0.0015;
const LINE_HEIGHT_PX = 16;

type View = Readonly<{scale: number; x: number; y: number}>;
type DragState = Readonly<{pointerId: number; startX: number; startY: number; originX: number; originY: number}>;

const INITIAL_VIEW: View = {scale: 1, x: 0, y: 0};

function clampScale(value: number): number {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, value));
}

/** Change the scale while keeping the canvas point (px, py) under the cursor fixed. */
function zoomAt(view: View, nextScale: number, px: number, py: number): View {
  const scale = clampScale(nextScale);
  const ratio = scale / view.scale;
  return {scale, x: px - (px - view.x) * ratio, y: py - (py - view.y) * ratio};
}

type OrgChartCanvasProps = Readonly<{
  /** Title block rendered on the left of the toolbar. */
  header: ReactNode;
  /** The chart itself; it is scaled and panned as one unit. */
  children: ReactNode;
}>;

/**
 * Org chart viewport: mouse wheel zooms around the cursor, dragging pans,
 * toolbar buttons zoom around the centre, clicking the percentage resets.
 * Keyboard: + / − zoom, 0 resets, arrow keys pan.
 */
export function OrgChartCanvas({header, children}: OrgChartCanvasProps) {
  const canvasRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<DragState | null>(null);
  const [view, setView] = useState<View>(INITIAL_VIEW);
  const [animate, setAnimate] = useState(false);
  const [dragging, setDragging] = useState(false);

  // React registers wheel listeners as passive, so preventDefault only works on a native listener.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (canvas === null) return;
    const onWheel = (event: WheelEvent): void => {
      event.preventDefault();
      const rect = canvas.getBoundingClientRect();
      const delta = event.deltaMode === 1 ? event.deltaY * LINE_HEIGHT_PX : event.deltaY;
      const px = event.clientX - rect.left - canvas.clientLeft;
      const py = event.clientY - rect.top - canvas.clientTop;
      setAnimate(false);
      setView(current => zoomAt(current, current.scale * Math.exp(-delta * WHEEL_SENSITIVITY), px, py));
    };
    canvas.addEventListener('wheel', onWheel, {passive: false});
    return () => canvas.removeEventListener('wheel', onWheel);
  }, []);

  function zoomFromCentre(factor: number): void {
    const canvas = canvasRef.current;
    const px = (canvas?.clientWidth ?? 0) / 2;
    const py = (canvas?.clientHeight ?? 0) / 2;
    setAnimate(true);
    setView(current => zoomAt(current, current.scale * factor, px, py));
  }

  function resetView(): void {
    setAnimate(true);
    setView(INITIAL_VIEW);
  }

  function panBy(dx: number, dy: number): void {
    setAnimate(true);
    setView(current => ({...current, x: current.x + dx, y: current.y + dy}));
  }

  function onPointerDown(event: ReactPointerEvent<HTMLDivElement>): void {
    if (event.button !== 0) return;
    if (event.target instanceof Element && event.target.closest('button, a, input, select, textarea')) return;
    dragRef.current = {pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, originX: view.x, originY: view.y};
    event.currentTarget.setPointerCapture(event.pointerId);
    setAnimate(false);
    setDragging(true);
  }

  function onPointerMove(event: ReactPointerEvent<HTMLDivElement>): void {
    const drag = dragRef.current;
    if (drag === null || drag.pointerId !== event.pointerId) return;
    const x = drag.originX + event.clientX - drag.startX;
    const y = drag.originY + event.clientY - drag.startY;
    setView(current => ({...current, x, y}));
  }

  function endDrag(event: ReactPointerEvent<HTMLDivElement>): void {
    if (dragRef.current?.pointerId !== event.pointerId) return;
    dragRef.current = null;
    setDragging(false);
  }

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>): void {
    const step = 48;
    switch (event.key) {
      case '+':
      case '=':
        zoomFromCentre(BUTTON_FACTOR);
        break;
      case '-':
      case '_':
        zoomFromCentre(1 / BUTTON_FACTOR);
        break;
      case '0':
        resetView();
        break;
      case 'ArrowLeft':
        panBy(step, 0);
        break;
      case 'ArrowRight':
        panBy(-step, 0);
        break;
      case 'ArrowUp':
        panBy(0, step);
        break;
      case 'ArrowDown':
        panBy(0, -step);
        break;
      default:
        return;
    }
    event.preventDefault();
  }

  const percent = Math.round(view.scale * 100);
  const canvasClass = dragging ? `${styles.orgCanvas} ${styles.orgCanvasDragging}` : styles.orgCanvas;

  return <>
    <div className={styles.orgChartToolbar}>
      {header}
      <div className={styles.orgControls}>
        <button aria-label="缩小" className={styles.orgZoomButton} disabled={view.scale <= MIN_SCALE} onClick={() => zoomFromCentre(1 / BUTTON_FACTOR)} title="缩小" type="button"><Minus aria-hidden="true" size={14} /></button>
        <button aria-label={`当前缩放 ${percent}%，点击重置`} className={styles.orgZoomValue} onClick={resetView} title="重置视图" type="button">{percent}%</button>
        <button aria-label="放大" className={styles.orgZoomButton} disabled={view.scale >= MAX_SCALE} onClick={() => zoomFromCentre(BUTTON_FACTOR)} title="放大" type="button"><Plus aria-hidden="true" size={14} /></button>
      </div>
    </div>
    <div
      aria-label="组织关系画布：滚轮缩放，拖动平移，+ / − 缩放，0 重置，方向键移动"
      className={canvasClass}
      onKeyDown={onKeyDown}
      onLostPointerCapture={endDrag}
      onPointerCancel={endDrag}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endDrag}
      ref={canvasRef}
      role="application"
      tabIndex={0}
    >
      <div className={styles.orgTree} style={{transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})`, transition: animate ? undefined : 'none'}}>
        {children}
      </div>
      <span aria-hidden="true" className={styles.orgCanvasHint}>滚轮缩放 · 拖动平移</span>
    </div>
  </>;
}
