import { X } from 'lucide-react';
import { type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, useEffect } from 'react';
import type { ScanStatus, TransferStatus } from '../types/magneto';

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
type ButtonSize = 'sm' | 'md';

export function Button({
    variant = 'secondary',
    size = 'md',
    className = '',
    ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & {
    variant?: ButtonVariant;
    size?: ButtonSize;
}) {
    const base =
        'inline-flex items-center justify-center gap-2 rounded-lg font-medium transition focus:outline-none focus-visible:ring-2 focus-visible:ring-accent-400/70 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer';

    const variants: Record<ButtonVariant, string> = {
        primary: 'bg-accent-400 text-zinc-950 hover:bg-accent-300 shadow-sm shadow-accent-500/20',
        secondary: 'border border-zinc-700/80 bg-zinc-900 text-zinc-100 hover:border-zinc-600 hover:bg-zinc-800',
        ghost: 'text-zinc-300 hover:bg-zinc-800/80 hover:text-zinc-100',
        danger: 'border border-red-500/30 bg-red-500/10 text-red-300 hover:bg-red-500/20 hover:text-red-200',
    };

    const sizes: Record<ButtonSize, string> = {
        sm: 'px-2.5 py-1.5 text-xs',
        md: 'px-4 py-2 text-sm',
    };

    return <button className={`${base} ${variants[variant]} ${sizes[size]} ${className}`} {...props} />;
}

export function TextInput({ className = '', ...props }: InputHTMLAttributes<HTMLInputElement>) {
    return (
        <input
            className={`w-full rounded-lg border border-zinc-800 bg-zinc-950/80 px-3.5 py-2.5 text-sm text-zinc-100 placeholder:text-zinc-500 focus:border-accent-400/70 focus:outline-none focus:ring-2 focus:ring-accent-400/20 ${className}`}
            {...props}
        />
    );
}

export function FieldError({ message }: { message?: string }) {
    if (!message) {
        return null;
    }
    return <p className="mt-1.5 text-xs text-red-400">{message}</p>;
}

export function TransferStatusBadge({ status }: { status: TransferStatus }) {
    const map: Record<TransferStatus, { label: string; style: string }> = {
        queued: { label: 'Queued', style: 'border-zinc-700 bg-zinc-800/80 text-zinc-300' },
        fetching_metadata: { label: 'Fetching Metadata', style: 'border-sky-500/30 bg-sky-500/10 text-sky-300' },
        downloading: { label: 'Downloading', style: 'border-accent-400/30 bg-accent-400/10 text-accent-300' },
        scanning: { label: 'Scanning', style: 'border-indigo-400/30 bg-indigo-400/10 text-indigo-300' },
        extracting: { label: 'Extracting', style: 'border-purple-400/30 bg-purple-400/10 text-purple-300' },
        completed: { label: 'Ready', style: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300' },
        failed: { label: 'Failed', style: 'border-red-500/30 bg-red-500/10 text-red-300' },
        cancelling: { label: 'Cancelling', style: 'border-orange-500/30 bg-orange-500/10 text-orange-300' },
        cancelled: { label: 'Cancelled', style: 'border-zinc-700 bg-zinc-900 text-zinc-400' },
        quarantined: { label: 'Quarantined', style: 'border-red-500/50 bg-red-500/20 text-red-200' },
    };

    const item = map[status];
    return (
        <span
            className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium ${item.style}`}
        >
            {item.label}
        </span>
    );
}

export function ScanStatusBadge({
    status,
    engine,
    summary,
}: {
    status: ScanStatus;
    engine: string | null;
    summary: string | null;
}) {
    const passed = {
        label: 'No threats detected',
        style: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300',
    };
    const map: Record<ScanStatus, { label: string; style: string }> = {
        pending: { label: 'Scan Pending', style: 'border-zinc-800 bg-zinc-900 text-zinc-400' },
        scanning: { label: 'Scanning...', style: 'border-indigo-400/30 bg-indigo-400/10 text-indigo-300' },
        clean: passed,
        segmented: passed,
        infected: { label: 'Threat Detected', style: 'border-red-500/50 bg-red-500/20 text-red-200' },
        partial: { label: 'Partial scan', style: 'border-amber-500/30 bg-amber-500/10 text-amber-300' },
        skipped: { label: 'Unscanned', style: 'border-zinc-700/80 bg-zinc-900 text-zinc-400' },
        failed: { label: 'Scan Failed', style: 'border-amber-500/30 bg-amber-500/10 text-amber-300' },
    };

    const item = map[status];
    return (
        <span
            title={summary ?? engine ?? undefined}
            className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium ${item.style}`}
        >
            {item.label}
        </span>
    );
}

export function Card({ children, className = '' }: { children: ReactNode; className?: string }) {
    return <div className={`rounded-xl border border-zinc-800/90 bg-zinc-900/70 ${className}`}>{children}</div>;
}

export function Modal({
    open,
    onClose,
    title,
    maxWidth = 'max-w-xl',
    children,
}: {
    open: boolean;
    onClose: () => void;
    title: string;
    maxWidth?: string;
    children: ReactNode;
}) {
    useEffect(() => {
        if (!open) {
            return;
        }
        function onKey(e: KeyboardEvent) {
            if (e.key === 'Escape') {
                onClose();
            }
        }
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [open, onClose]);

    if (!open) {
        return null;
    }

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-[2px]"
            onMouseDown={(e) => {
                if (e.target === e.currentTarget) {
                    onClose();
                }
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label={title}
                className={`w-full ${maxWidth} rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl shadow-black/60 overflow-hidden`}
            >
                <div className="flex items-center justify-between border-b border-zinc-800/90 px-5 py-4">
                    <h2 className="text-base font-semibold text-zinc-100">{title}</h2>
                    <button
                        type="button"
                        onClick={onClose}
                        aria-label="Close modal"
                        className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 transition cursor-pointer"
                    >
                        <X className="h-4 w-4" />
                    </button>
                </div>
                <div className="p-5">{children}</div>
            </div>
        </div>
    );
}
