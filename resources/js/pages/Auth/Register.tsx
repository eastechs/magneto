import { Form, Head } from '@inertiajs/react';
import { Magnet, ShieldCheck } from 'lucide-react';
import { Button, Card, FieldError, TextInput } from '../../components/ui';

export default function Register() {
    return (
        <>
            <Head title="Owner Setup · Magneto" />
            <div className="fixed inset-x-0 top-0 h-11 magneto-drag" />
            <div className="min-h-screen bg-zinc-950 text-zinc-100 flex items-center justify-center p-4">
                <div className="w-full max-w-md">
                    <div className="mb-6 flex flex-col items-center text-center">
                        <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-accent-400 text-zinc-950 shadow-lg shadow-accent-500/20">
                            <Magnet className="h-6 w-6" />
                        </span>
                        <h1 className="mt-4 text-2xl font-semibold tracking-tight text-zinc-50">Set up Magneto</h1>
                        <p className="mt-1 text-sm text-zinc-400">Create your owner account for this server</p>
                    </div>

                    <Card className="p-6">
                        <div className="mb-4 flex items-start gap-2.5 rounded-lg border border-emerald-500/20 bg-emerald-500/10 p-3 text-xs text-emerald-200">
                            <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-400 mt-0.5" />
                            <span>
                                Run <code>owner:code</code> with the Magneto CLI on your server. Registration closes
                                when you create the owner account.
                            </span>
                        </div>

                        <Form action="/register" method="post" className="space-y-4">
                            {({ errors, processing }) => (
                                <>
                                    <div>
                                        <label
                                            htmlFor="setup_code"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Server setup code
                                        </label>
                                        <TextInput
                                            id="setup_code"
                                            name="setup_code"
                                            type="password"
                                            autoComplete="one-time-code"
                                            autoFocus
                                            required
                                        />
                                        <FieldError message={errors.setup_code} />
                                    </div>
                                    <div>
                                        <label
                                            htmlFor="name"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Name
                                        </label>
                                        <TextInput
                                            id="name"
                                            type="text"
                                            name="name"
                                            autoComplete="name"
                                            required
                                            placeholder="Dave"
                                        />
                                        <FieldError message={errors.name} />
                                    </div>

                                    <div>
                                        <label
                                            htmlFor="email"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Email
                                        </label>
                                        <TextInput
                                            id="email"
                                            type="email"
                                            name="email"
                                            autoComplete="email"
                                            required
                                            placeholder="you@example.com"
                                        />
                                        <FieldError message={errors.email} />
                                    </div>

                                    <div>
                                        <label
                                            htmlFor="password"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Password
                                        </label>
                                        <TextInput
                                            id="password"
                                            type="password"
                                            name="password"
                                            autoComplete="new-password"
                                            required
                                            placeholder="At least 8 characters"
                                        />
                                        <FieldError message={errors.password} />
                                    </div>

                                    <div>
                                        <label
                                            htmlFor="password_confirmation"
                                            className="block text-xs font-medium text-zinc-300 mb-1.5"
                                        >
                                            Confirm Password
                                        </label>
                                        <TextInput
                                            id="password_confirmation"
                                            type="password"
                                            name="password_confirmation"
                                            autoComplete="new-password"
                                            required
                                            placeholder="Repeat password"
                                        />
                                        <FieldError message={errors.password_confirmation} />
                                    </div>

                                    <Button type="submit" variant="primary" className="w-full" disabled={processing}>
                                        {processing ? 'Creating account...' : 'Create owner account'}
                                    </Button>
                                </>
                            )}
                        </Form>
                    </Card>
                </div>
            </div>
        </>
    );
}
