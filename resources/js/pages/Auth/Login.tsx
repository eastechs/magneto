import { Form, Head } from '@inertiajs/react';
import { Magnet } from 'lucide-react';
import { Button, Card, FieldError, TextInput } from '../../components/ui';

export default function Login() {
    return (
        <>
            <Head title="Sign In · Magneto" />
            <div className="fixed inset-x-0 top-0 h-11 magneto-drag" />
            <div className="min-h-screen bg-zinc-950 text-zinc-100 flex items-center justify-center p-4">
                <div className="w-full max-w-sm">
                    <div className="mb-6 flex flex-col items-center text-center">
                        <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-accent-400 text-zinc-950 shadow-lg shadow-accent-500/20">
                            <Magnet className="h-6 w-6" />
                        </span>
                        <h1 className="mt-4 text-2xl font-semibold tracking-tight text-zinc-50">Sign in to Magneto</h1>
                        <p className="mt-1 text-sm text-zinc-400">Your private cloud download manager</p>
                    </div>

                    <Card className="p-6">
                        <Form action="/login" method="post" className="space-y-4">
                            {({ errors, processing }) => (
                                <>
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
                                            autoFocus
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
                                            autoComplete="current-password"
                                            required
                                            placeholder="••••••••"
                                        />
                                        <FieldError message={errors.password} />
                                    </div>

                                    <label className="flex items-center gap-2 text-xs text-zinc-400 select-none cursor-pointer">
                                        <input
                                            type="checkbox"
                                            name="remember"
                                            defaultChecked
                                            className="h-4 w-4 rounded border-zinc-700 bg-zinc-950 accent-accent-400"
                                        />
                                        Keep me signed in on this device
                                    </label>

                                    <Button type="submit" variant="primary" className="w-full" disabled={processing}>
                                        {processing ? 'Signing in...' : 'Sign in'}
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
