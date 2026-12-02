import { writeFileSync } from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
const root = path.resolve(process.argv[2] || process.cwd());
const output = path.resolve(process.argv[3] || 'audit16_math_plaintext_results.json');
const { formatTexForPlainText } = await import(pathToFileURL(path.join(root, 'frontend/src/lib/mathFormat.ts')).href);

const texInputs = [String.raw`x`, String.raw`\hat{x}`, String.raw`\bar{x}`, String.raw`\overline{x}`, String.raw`\vec{x}`, String.raw`\frac{r}{s}`, String.raw`\sqrt{n^2+z^2}`, String.raw`\underline{x+y}`, String.raw`\hat{\bar{x}}`, String.raw`\vec{x}_i`, String.raw`\unknown{x}`];
const results = texInputs.map(tex => ({ tex, plain: formatTexForPlainText(tex) }));
writeFileSync(output, JSON.stringify({ observation: 'Exact unmodified frontend mathFormat.ts from ' + root + '; Node ' + process.version, results }, null, 2));
console.log(JSON.stringify(results, null, 2));
