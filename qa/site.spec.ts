// A página de site/ e o design system em seis larguras, nos dois temas, com e sem movimento, nos três navegadores.
// PRINTS=<pasta> grava os prints, só no Chromium. SITE_URL=<endereço> confere a página já publicada.
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';

const sizes = [[320, 568], [375, 812], [768, 1024], [1024, 768], [1440, 900], [1920, 1080]];
const publishedUrl = process.env.SITE_URL;
const pages = [
    { name: 'pagina', url: publishedUrl ?? 'http://edgeling.test/site/index.html', links: 3 },
    ...(publishedUrl ? [] : [{ name: 'design-system', url: 'http://edgeling.test/docs/design/design-system.html', links: 0 }]),
];

let problems: string[];

test.beforeEach(async ({ page, context }) => {
    problems = [];
    page.on('pageerror', (error) => problems.push(`erro na página: ${error.message}`));
    page.on('console', (message) => message.type() === 'error' && problems.push(`erro no console: ${message.text()}`));
    page.on('response', (response) => response.status() >= 400 && problems.push(`${response.status()} em ${response.url()}`));

    if (publishedUrl) {
        return;
    }

    // Os arquivos saem direto do disco: sem servidor, sem porta e sem rede. Os ícones do vídeo no WebKit são blob: e passam.
    await context.route(/^https?:/, (route) => {
        const { hostname, pathname } = new URL(route.request().url());

        return hostname === 'edgeling.test' ? route.fulfill({ path: join(import.meta.dirname, '..', pathname) }) : route.abort();
    });
});

test.afterEach(() => expect(problems).toEqual([]));

// Roda dentro da página e devolve o que está errado nela.
async function inspect(isReduced: boolean) {
    const found = new Set<string>();
    const root = document.documentElement;
    const describe = (node: Element) => `${node.tagName.toLowerCase()} "${(node.getAttribute('aria-label') ?? node.textContent ?? '').trim().replace(/\s+/g, ' ').slice(0, 40)}"`;
    const paint = () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));

    const ancestors = (node: Element) => {
        const list: Element[] = [];

        for (let each: Element | null = node; each && each !== root; each = each.parentElement) {
            list.push(each);
        }

        return list;
    };

    await paint();
    const animations = document.getAnimations();

    if (isReduced && animations.length) {
        found.add(`movimento com prefers-reduced-motion: ${animations.length} animações`);
    }

    animations.forEach((animation) => animation.finish());

    for (const image of document.images) {
        image.loading = 'eager';
        await image.decode().catch(() => {});

        if (!image.naturalWidth) {
            found.add(`imagem quebrada: ${image.currentSrc}`);
        }
    }

    await document.fonts.ready;

    if (![...document.fonts].some((face) => face.family.includes('Big Shoulders') && face.status === 'loaded')) {
        found.add('fonte não carregou: Big Shoulders');
    }

    scrollTo({ top: 0, behavior: 'instant' });
    await paint();

    if (root.scrollWidth > root.clientWidth) {
        found.add(`rolagem lateral: ${root.scrollWidth} em ${root.clientWidth} px`);
    }

    // Ficam fora da tela de propósito: o atalho, até ter foco, e o cabeçalho da tabela no celular, que segue para leitor de tela.
    const isShown = (node: Element) => {
        const offscreen = node.closest('.pular, thead');

        return node.checkVisibility({ visibilityProperty: true }) && !(offscreen && offscreen.getBoundingClientRect().right < 0);
    };

    type Box = { owner: Element, left: number, top: number, right: number, bottom: number };
    // Com foco, o atalho cobre o topo até a pessoa sair dele. É o papel dele, então só ele pode ficar por cima.
    const isSkipLink = (node: Element) => node.matches('.pular');
    const lines: (Box & { text: Node })[] = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);

    while (walker.nextNode()) {
        const text = walker.currentNode as Text;
        const owner = text.parentElement!;

        if (!text.data.trim() || !isShown(owner)) {
            continue;
        }

        const holder = ancestors(owner).find((each) => getComputedStyle(each).display !== 'inline')!;
        const edge = holder.getBoundingClientRect();
        const range = document.createRange();
        range.selectNodeContents(text);
        const rects = [...range.getClientRects()].filter(({ width, height }) => width >= 1 && height >= 1);

        // Comando, endereço e cabeçalho podem quebrar em qualquer letra; palavra comum, não.
        for (const { 0: word, index } of rects.length > 1 ? text.data.matchAll(/(?<!\S)[\p{L}\p{N}]{2,20}(?!\S)/gu) : []) {
            range.setStart(text, index);
            range.setEnd(text, index + word.length);

            if (new Set([...range.getClientRects()].filter(({ width }) => width >= 1).map(({ top }) => Math.round(top))).size > 1) {
                found.add(`palavra partida: ${word}`);
            }
        }

        for (const { left, top, right, bottom } of rects) {
            if (left < -1 || right > innerWidth + 1) {
                found.add(`texto fora da tela: ${describe(owner)}`);
            }

            if (left < edge.left - 1 || right > edge.right + 1) {
                found.add(`texto vaza da caixa: ${describe(owner)}`);
            }

            const isCut = ancestors(owner).some((each) => {
                const box = each.getBoundingClientRect();
                const { overflowX, overflowY } = getComputedStyle(each);

                return (overflowX !== 'visible' && (left < box.left - 1 || right > box.right + 1)) || (overflowY !== 'visible' && (top < box.top - 1 || bottom > box.bottom + 1));
            });

            if (isCut) {
                found.add(`texto cortado: ${describe(owner)}`);
            }

            lines.push({ text, owner, left, top, right, bottom });
        }
    }

    // O retângulo da linha inclui a folga da fonte, tirada aqui: só conta letra em cima de letra.
    const inked = lines.filter(({ owner }) => !isSkipLink(owner)).map((line) => {
        const slack = (line.bottom - line.top) / 4;

        return { ...line, top: line.top + slack, bottom: line.bottom - slack };
    }).sort((first, second) => first.top - second.top);

    inked.forEach((line, position) => {
        for (const other of inked.slice(position + 1)) {
            if (other.top >= line.bottom) {
                break;
            }

            if (other.text !== line.text && other.left < line.right - 1 && line.left < other.right - 1) {
                found.add(`texto sobreposto: ${describe(line.owner)} e ${describe(other.owner)}`);
            }
        }
    });

    const controls: Box[] = [];

    for (const control of document.querySelectorAll('a[href], button, video')) {
        if (!isShown(control)) {
            continue;
        }

        const box = control.getBoundingClientRect();
        // Link no meio de uma frase tem a altura da linha: é a exceção "inline" da WCAG 2.5.8.
        const isInSentence = getComputedStyle(control).display === 'inline' && control.parentElement!.textContent!.trim() !== control.textContent!.trim();

        if (!isInSentence && (box.width < 23.99 || box.height < 23.99)) {
            found.add(`alvo menor que 24 px: ${describe(control)} ${Math.round(box.width)}x${Math.round(box.height)}`);
        }

        if (box.left < -1 || box.right > innerWidth + 1) {
            found.add(`controle fora da tela: ${describe(control)}`);
        }

        const [{ left, top, right, bottom }] = control.getClientRects();
        controls.push({ owner: control, left, top, right, bottom });
    }

    // Desce a página inteira e confere o que está por cima do meio de cada linha e de cada controle.
    let pending: Box[] = [...lines, ...controls];

    for (let offset = 0; pending.length; offset += innerHeight * 0.8) {
        scrollTo({ top: offset, behavior: 'instant' });
        pending = pending.filter(({ owner, left, top, right, bottom }) => {
            const y = (top + bottom) / 2 - scrollY;

            if (y <= 1 || y >= innerHeight - 1) {
                return true;
            }

            const above = document.elementFromPoint((left + right) / 2, y);

            if (!above || !(owner.contains(above) || isSkipLink(above))) {
                found.add(`coberto: ${describe(owner)} por ${above ? `${describe(above)} .${above.className}` : 'nada'}`);
            }

            return false;
        });

        if (scrollY + 1 < offset) {
            break;
        }
    }

    pending.forEach(({ owner }) => found.add(`inalcançável com a rolagem: ${describe(owner)}`));
    scrollTo({ top: 0, behavior: 'instant' });

    // Contraste AA com as cores calculadas. A página só usa cor sólida, então basta o primeiro fundo pintado.
    const luminance = (color: string) => {
        const [red, green, blue] = color.match(/[\d.]+/g)!.slice(0, 3).map((value) => Number(value) / 255).map((value) => (value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4));

        return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
    };

    for (const owner of new Set(lines.map((line) => line.owner))) {
        if (owner.closest(':disabled')) {
            continue;
        }

        const { color, fontSize, fontWeight } = getComputedStyle(owner);
        const pixels = parseFloat(fontSize);
        const minimum = pixels >= 24 || (pixels >= 18.66 && Number(fontWeight) >= 700) ? 3 : 4.5;
        const paper = ancestors(owner).map((each) => getComputedStyle(each).backgroundColor).find((each) => each !== 'rgba(0, 0, 0, 0)')!;
        const [high, low] = [luminance(color), luminance(paper)].sort((first, second) => second - first);
        const ratio = (high + 0.05) / (low + 0.05);

        if (ratio < minimum) {
            found.add(`contraste ${ratio.toFixed(2)}, mínimo ${minimum}: ${describe(owner)}`);
        }
    }

    return [...found];
}

async function open(page: Page, url: string, width: number, height: number, colorScheme: 'dark' | 'light', reducedMotion: 'no-preference' | 'reduce') {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({ colorScheme, reducedMotion });
    await page.goto(url);
}

for (const { name, url, links } of pages) {
    for (const [width, height] of sizes) {
        for (const colorScheme of ['dark', 'light'] as const) {
            for (const reducedMotion of ['no-preference', 'reduce'] as const) {
                test(`${name}, ${width} px, ${colorScheme}, movimento ${reducedMotion}`, async ({ page, browserName }) => {
                    await open(page, url, width, height, colorScheme, reducedMotion);
                    await expect(page.locator('nav a:not(.marca)').filter({ visible: true })).toHaveCount(links);
                    const found = await page.evaluate(inspect, reducedMotion === 'reduce');

                    if (process.env.PRINTS && browserName === 'chromium' && reducedMotion === 'reduce') {
                        await page.screenshot({ path: join(process.env.PRINTS, `${name}-${colorScheme}-${width}.png`), fullPage: true });
                    }

                    expect(found).toEqual([]);
                });
            }
        }
    }
}

// Em 320 x 568 cabe o primeiro pedido; nas outras, o acerto também.
for (const [width, height] of sizes) {
    test(`primeira dobra em ${width} px: o percurso medido aparece sem rolar`, async ({ page }) => {
        await open(page, pages[0].url, width, height, 'dark', 'reduce');
        const box = await page.locator('.medida strong').nth(width === 320 ? 0 : 1).boundingBox();
        expect(box!.y + box!.height).toBeLessThanOrEqual(height);
    });
}

test('repetir redesenha as voltas e some com movimento reduzido', async ({ page }) => {
    await open(page, pages[0].url, 375, 812, 'dark', 'reduce');
    await expect(page.locator('#repetir')).toBeHidden();

    await open(page, pages[0].url, 375, 812, 'dark', 'no-preference');
    const running = () => page.evaluate(() => document.getAnimations().filter(({ playState }) => playState === 'running').length);
    await page.evaluate(() => document.getAnimations().forEach((animation) => animation.finish()));
    expect(await running()).toBe(0);
    await page.getByRole('button', { name: 'Repetir' }).click();
    expect(await running()).toBeGreaterThan(0);
});

test('o vídeo só toca se a pessoa mandar, e os arquivos dele existem', async ({ page }) => {
    await open(page, pages[0].url, 375, 812, 'dark', 'reduce');
    const { files, ...state } = await page.locator('video').evaluate((node: HTMLVideoElement) => ({
        autoplay: node.autoplay, controls: node.controls, muted: node.muted, paused: node.paused, preload: node.preload,
        files: [node.poster, node.querySelector('source')!.src],
    }));
    expect(state).toEqual({ autoplay: false, controls: true, muted: true, paused: true, preload: 'none' });
    expect(await page.evaluate((urls) => Promise.all(urls.map(async (url) => (await fetch(url)).headers.get('content-type'))), files)).toEqual(['image/png', 'video/mp4']);
});

test('Tab chega a todo controle, com o foco à vista', async ({ page, browserName }) => {
    await open(page, pages[0].url, 375, 812, 'light', 'no-preference');
    // No Safari do macOS, o Tab sozinho pula os links.
    const key = browserName === 'webkit' && process.platform === 'darwin' ? 'Alt+Tab' : 'Tab';
    await page.keyboard.press(key);
    await expect(page.locator('.pular')).toBeFocused();
    expect(await page.evaluate(inspect, false)).toEqual([]);

    const controls = page.locator('a[href], button, video').filter({ visible: true });
    const total = await controls.count();
    const seen = new Set<number>();

    for (let press = 0; press < 80 && seen.size < total; press++) {
        const focus = await page.evaluate(() => {
            const node = document.activeElement!;
            const { top, bottom } = node.getBoundingClientRect();
            const index = [...document.querySelectorAll('a[href], button, video')].indexOf(node);

            // O vídeo mostra o foco nos controles dele, que são do navegador.
            return { index, isVisible: node.matches('video') || (getComputedStyle(node).outlineStyle === 'solid' && bottom > 0 && top < innerHeight), text: node.textContent!.trim() };
        });

        if (focus.index >= 0) {
            expect(focus.isVisible, `foco à vista em "${focus.text}"`).toBe(true);
            seen.add(focus.index);
        }

        await page.keyboard.press(key);
    }

    expect(seen.size).toBe(total);
});

test.describe('sem JavaScript', () => {
    test.use({ javaScriptEnabled: false, viewport: { width: 375, height: 812 } });

    test('os quatro pedidos aparecem e o botão que depende dele não', async ({ page }) => {
        await page.goto(pages[0].url);
        await expect(page.locator('.medida strong').filter({ visible: true })).toHaveText(['129,7 ms', '0,8 ms', '128,9 ms', '127,7 ms']);
        await expect(page.locator('#repetir')).toBeHidden();
    });
});

// A prova de que a conferência pega o que promete: cada estrago precisa aparecer com o nome dele.
const damages = [
    ['rolagem lateral', 'footer .largura { width: 1200px }'],
    ['texto fora da tela', '.chamada p { width: 1200px; max-width: none }'],
    ['texto cortado', '.chamada p { height: 20px; overflow: hidden }'],
    ['texto vaza da caixa', '.botao { width: 60px; white-space: nowrap }'],
    ['palavra partida', 'h1 { width: 60px; overflow-wrap: anywhere }'],
    ['texto sobreposto', '#nao-entrou p { margin-top: -40px }'],
    ['coberto', '.abertura { position: relative } .abertura::after { content: ""; position: absolute; inset: 0; z-index: 9 }'],
    ['alvo menor que 24 px', '.botao { padding: 0; line-height: 14px }'],
    ['controle fora da tela', '.botao { position: relative; left: 340px }'],
    ['contraste', '.chamada p { color: #8a8a8a }'],
    ['movimento', 'h1 { animation: ida 9s !important }'],
    ['imagem quebrada', ''],
];

for (const [problem, style] of damages) {
    test(`a conferência acusa ${problem}`, async ({ page }) => {
        await open(page, pages[0].url, 375, 812, 'light', 'reduce');

        if (style) {
            await page.addStyleTag({ content: style });
        } else {
            await page.locator('.cenas source').first().evaluate((source: HTMLSourceElement) => (source.srcset = 'data:image/png;base64,AAAA'));
        }

        expect((await page.evaluate(inspect, true)).filter((each) => each.startsWith(problem))).not.toEqual([]);
    });
}
