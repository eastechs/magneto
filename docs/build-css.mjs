import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compile } from '@tailwindcss/node';
import { Scanner } from '@tailwindcss/oxide';
import { format } from 'vite-plus/fmt';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const inputPath = path.join(__dirname, 'src.css');
const indexPath = path.join(__dirname, 'index.html');
const outputPath = path.join(__dirname, 'assets', 'site.css');

const css = fs.readFileSync(inputPath, 'utf8');
const compiler = await compile(css, {
    base: __dirname,
    onDependency() {},
});

const scanner = new Scanner({
    sources: [
        { base: __dirname, pattern: 'index.html', negated: false },
        { base: __dirname, pattern: 'site.js', negated: false },
    ],
});

const candidates = scanner.scan();
const { code: output, errors } = await format(outputPath, compiler.build(candidates), {
    printWidth: 120,
    tabWidth: 4,
    singleQuote: true,
});
if (errors.length) throw new Error(JSON.stringify(errors));

const index = fs.readFileSync(indexPath, 'utf8');
const stylesheet = /href="assets\/site\.css(?:\?v=[a-f0-9]+)?"/;
if (!stylesheet.test(index)) throw new Error('Missing site.css link in docs/index.html');
const version = createHash('sha256').update(output).digest('hex').slice(0, 12);
const updated = index.replace(stylesheet, `href="assets/site.css?v=${version}"`);

fs.mkdirSync(path.dirname(outputPath), { recursive: true });
fs.writeFileSync(outputPath, output);
if (updated !== index) fs.writeFileSync(indexPath, updated);
console.log(
    `Built ${path.relative(process.cwd(), outputPath)} (${(output.length / 1024).toFixed(1)} KB, ${candidates.length} candidates)`,
);
