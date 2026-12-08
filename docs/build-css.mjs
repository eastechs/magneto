import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compile } from '@tailwindcss/node';
import { Scanner } from '@tailwindcss/oxide';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const inputPath = path.join(__dirname, 'src.css');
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
const output = compiler.build(candidates);

fs.mkdirSync(path.dirname(outputPath), { recursive: true });
fs.writeFileSync(outputPath, output);
console.log(
    `Built ${path.relative(process.cwd(), outputPath)} (${(output.length / 1024).toFixed(1)} KB, ${candidates.length} candidates)`,
);
