import { writeFileSync } from 'node:fs';
import path from 'node:path';
import {pathToFileURL} from 'node:url';
const root=path.resolve(process.argv[2] || process.cwd());
const outputDir=path.resolve(process.argv[3] || process.cwd());
const {formatTexForPlainText}=await import(pathToFileURL(path.join(root,'frontend/src/lib/mathFormat.ts')).href);

const texInputs = [String.raw`x`, String.raw`\hat{x}`, String.raw`\bar{x}`, String.raw`\overline{x}`, String.raw`\vec{x}`, String.raw`\frac{r}{s}`, String.raw`\sqrt{n^2+z^2}`];
const results = texInputs.map(tex => ({ tex, plain: formatTexForPlainText(tex) }));
writeFileSync(path.join(outputDir,'audit_math_plaintext_results.json'), JSON.stringify({ observation: 'Replay using supplied repository mathFormat.ts; see original audit results for baseline evidence', results }, null, 2));
console.log(JSON.stringify(results, null, 2));
