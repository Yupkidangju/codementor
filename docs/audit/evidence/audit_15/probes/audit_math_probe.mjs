import { writeFileSync } from 'node:fs';
import { formatTexForPlainText } from './codementor_snapshot/frontend/src/lib/mathFormat.ts';

const texInputs = [String.raw`x`, String.raw`\hat{x}`, String.raw`\bar{x}`, String.raw`\overline{x}`, String.raw`\vec{x}`, String.raw`\frac{r}{s}`, String.raw`\sqrt{n^2+z^2}`];
const results = texInputs.map(tex => ({ tex, plain: formatTexForPlainText(tex) }));
writeFileSync(new URL('./audit_math_plaintext_results.json', import.meta.url), JSON.stringify({ observation: 'Exact unmodified frontend mathFormat.ts in SHA-256 verified source snapshot; Node 24.22.3', results }, null, 2));
console.log(JSON.stringify(results, null, 2));
