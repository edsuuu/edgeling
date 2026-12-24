// Reproduz gravações asciicast no Chrome headless e junta os quadros em mp4.
// Uso: node capturar.mjs sessao.cast [outra.cast...] saida.mp4
// Ao lado do mp4 fica um png com o último quadro de cada gravação (cortado na última linha), sem o número que ordena a cena,
// e outro, `-mobile`, com a mesma gravação em 44 colunas, com as linhas dobradas: no celular, 100 colunas ficam pequenas demais para ler.
import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { basename, dirname, join } from 'node:path';
import { chromium } from '@playwright/test';

const STEP = 0.1;
const HOLD = 2; // segundos parados no fim de cada gravação
const MAX_IDLE = 2; // espera maior que isto (compilação, por exemplo) é encurtada

const MOBILE_COLUMNS = 44;

const casts = process.argv.slice(2, -1);
const output = process.argv.at(-1);

if (casts.length === 0 || !output.endsWith('.mp4')) {
    console.error('uso: node capturar.mjs sessao.cast [outra.cast...] saida.mp4');
    process.exit(1);
}

// O terminal quebra em qualquer letra. Aqui a linha quebra no espaço, e só o que não cabe sozinho fica para o terminal.
function foldLine(line) {
    let column = 0;

    return line.split(/(?<= )/).map((word) => {
        const width = word.replace(/\x1b\[[\d;]*m/g, '').length;
        const isWrapped = column > 0 && column + width > MOBILE_COLUMNS && width <= MOBILE_COLUMNS;
        column = ((isWrapped ? 0 : column) + width) % MOBILE_COLUMNS;

        return isWrapped ? `\r\n${word}` : word;
    }).join('');
}

const frames = await mkdtemp('/tmp/edgeling-quadros-');
const browser = await chromium.launch({ channel: 'chrome', headless: true });
let total = 0;

try {
    const page = await browser.newPage({ viewport: { width: 1040, height: 640 } });
    const mobile = await browser.newPage({ viewport: { width: 464, height: 1240 }, deviceScaleFactor: 2 });
    await page.goto(new URL('player.html', import.meta.url).href);
    await mobile.goto(page.url());

    for (const cast of casts) {
        const [header, ...lines] = (await readFile(cast, 'utf8')).trim().split('\n').map(JSON.parse);
        const events = [];
        let previous = 0;
        let clock = 0;

        for (const [time, , data] of lines) {
            clock += Math.min(time - previous, MAX_IDLE);
            previous = time;
            events.push({ time: clock, data });
        }

        await page.evaluate(([cols, rows]) => window.abrir(cols, rows), [header.width, header.height]);

        let next = 0;
        let image = await page.screenshot();

        for (let now = 0; now <= clock + HOLD; now += STEP) {
            let data = '';

            while (next < events.length && events[next].time <= now) {
                data += events[next].data;
                next++;
            }

            if (data !== '') {
                await page.evaluate((text) => window.escrever(text), data);
                image = await page.screenshot();
            }

            await writeFile(join(frames, `${String(total).padStart(6, '0')}.png`), image);
            total++;
        }

        // O número na frente do nome só ordena as cenas no vídeo.
        const name = join(dirname(output), basename(cast, '.cast').replace(/^\d+-/, ''));

        await mobile.evaluate((columns) => window.abrir(columns, 60), MOBILE_COLUMNS);
        await mobile.evaluate((text) => window.escrever(text), events.map(({ data }) => data).join('').split('\r\n').map(foldLine).join('\r\n'));

        for (const [view, path] of [[page, `${name}.png`], [mobile, `${name}-mobile.png`]]) {
            const height = await view.evaluate(() => window.alturaUsada());
            await view.screenshot({ path, clip: { x: 0, y: 0, width: view.viewportSize().width, height } });
        }
    }

    execFileSync('ffmpeg', [
        '-y', '-loglevel', 'error',
        '-framerate', String(1 / STEP),
        '-i', join(frames, '%06d.png'),
        '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-movflags', '+faststart',
        output,
    ], { stdio: 'inherit' });
} finally {
    await browser.close();
    await rm(frames, { recursive: true, force: true });
}

console.log(`${output}: ${total} quadros`);
