import { AlertTriangle, CheckCircle2, Info, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';

export type ToastVariant = 'success' | 'error' | 'info';

type ToastItem = {
    id: number;
    message: string;
    variant: ToastVariant;
    durationMs: number;
};

type Listener = (items: ToastItem[]) => void;

let nextToastId = 1;
let toastQueue: ToastItem[] = [];
const listeners = new Set<Listener>();
const seenToastSources = new WeakSet<object>();

function emit() {
    const snapshot = [...toastQueue];
    for (const listener of listeners) {
        listener(snapshot);
    }
}

export function pushToastOnce(source: object | null | undefined, message: string, variant?: ToastVariant) {
    if (source && typeof source === 'object') {
        if (seenToastSources.has(source)) {
            return;
        }
        seenToastSources.add(source);
    }
    pushToast(message, variant);
}

export function inferToastVariant(message: string): ToastVariant {
    const lower = message.toLowerCase();
    if (
        lower.includes('failed') ||
        lower.includes('error') ||
        lower.includes('could not') ||
        lower.includes('invalid')
    ) {
        return 'error';
    }
    if (lower.startsWith('no ') || lower.includes('already empty') || lower.includes('cancelling')) {
        return 'info';
    }
    return 'success';
}

export function pushToast(message: string, variant?: ToastVariant) {
    const trimmed = message.trim();
    if (!trimmed) {
        return;
    }
    const resolvedVariant = variant ?? inferToastVariant(trimmed);
    const durationMs = resolvedVariant === 'error' ? 6500 : 4500;
    const item: ToastItem = {
        id: nextToastId++,
        message: trimmed,
        variant: resolvedVariant,
        durationMs,
    };

    toastQueue = [item, ...toastQueue].slice(0, 4);
    emit();
}

export function dismissToast(id: number) {
    const next = toastQueue.filter((item) => item.id !== id);
    if (next.length !== toastQueue.length) {
        toastQueue = next;
        emit();
    }
}

function ToastCard({ item }: { item: ToastItem }) {
    const [hovered, setHovered] = useState(false);
    const remainingRef = useRef(item.durationMs);
    const startedAtRef = useRef(Date.now());

    useEffect(() => {
        if (hovered) {
            remainingRef.current = Math.max(400, remainingRef.current - (Date.now() - startedAtRef.current));
            return;
        }
        startedAtRef.current = Date.now();
        const timer = window.setTimeout(() => {
            dismissToast(item.id);
        }, remainingRef.current);
        return () => window.clearTimeout(timer);
    }, [hovered, item.id]);

    const styles = {
        success: {
            border: 'border-accent-400/35',
            icon: <CheckCircle2 className="h-4 w-4 shrink-0 text-accent-400 mt-0.5" />,
        },
        error: {
            border: 'border-red-500/40',
            icon: <AlertTriangle className="h-4 w-4 shrink-0 text-red-400 mt-0.5" />,
        },
        info: {
            border: 'border-zinc-700/90',
            icon: <Info className="h-4 w-4 shrink-0 text-sky-400 mt-0.5" />,
        },
    }[item.variant];

    return (
        <div
            role={item.variant === 'error' ? 'alert' : 'status'}
            onMouseEnter={() => setHovered(true)}
            onMouseLeave={() => setHovered(false)}
            className={`pointer-events-auto flex items-start gap-2.5 rounded-xl border ${styles.border} bg-zinc-900/95 px-3.5 py-3 text-xs text-zinc-100 shadow-2xl shadow-black/70 backdrop-blur-md transition`}
        >
            {styles.icon}
            <span className="min-w-0 flex-1 leading-relaxed text-zinc-200">{item.message}</span>
            <button
                type="button"
                onClick={() => dismissToast(item.id)}
                aria-label="Dismiss notification"
                className="rounded-md p-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer shrink-0"
            >
                <X className="h-3.5 w-3.5" />
            </button>
        </div>
    );
}

export default function ToastViewport() {
    const [items, setItems] = useState<ToastItem[]>(() => [...toastQueue]);

    useEffect(() => {
        const listener: Listener = (next) => setItems(next);
        listeners.add(listener);
        setItems([...toastQueue]);
        return () => {
            listeners.delete(listener);
        };
    }, []);

    if (items.length === 0) {
        return null;
    }

    return (
        <div
            aria-live="polite"
            className="pointer-events-none fixed top-16 right-4 z-50 flex w-[calc(100vw-2rem)] max-w-sm flex-col gap-2 md:top-4"
        >
            {items.map((item) => (
                <ToastCard key={item.id} item={item} />
            ))}
        </div>
    );
}
