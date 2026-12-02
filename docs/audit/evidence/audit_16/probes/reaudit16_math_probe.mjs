import { writeFileSync } from 'node:fs';
import { formatTexForPlainText } from './codementor_snapshot16/frontend/src/lib/mathFormat.ts';

const texInputs = [String.raw`x`, String.raw`\hat{x}`, String.raw`\bar{x}`, String.raw`\overline{x}`, String.raw`\vec{x}`, String.raw`\frac{r}{s}`, String.raw`\sqrt{n^2+z^2}`, String.raw`\underline{x+y}`, String.raw`\hat{\bar{x}}`, String.raw`\vec{x}_i`, String.raw`\unknown{x}`];
const results = texInputs.map(tex => ({ tex, plain: formatTexForPlainText(tex) }));
writeFileSync(new URL('./reaudit16/math_plaintext_results.json', import.meta.url), JSON.stringify({ observation: 'Exact unmodified frontend mathFormat.ts in snapshot16; Node ' + process.version, results }, null, 2));
console.log(JSON.stringify(results, null, 2));
