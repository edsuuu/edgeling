// A página de site/ e o design system em seis larguras, nos dois temas, com e sem movimento, e nos tamanhos entre elas, nos três navegadores.
// PRINTS=<pasta> grava os prints, só no Chromium. SITE_URL=<endereço> confere a página já publicada.
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';

const sizes = [[320, 568], [375, 812], [768, 1024], [1024, 768], [1440, 900], [1920, 1080]];
// Entre um desenho e outro: celular deitado, janela dividida e os dois lados de cada limite do CSS.
const betweenSizes = [[640, 900], [641, 900], [667, 375], [700, 900], [740, 360], [767, 1024], [768, 600], [844, 390], [932, 430], [999, 700], [1000, 700], [1180, 820], [1280, 720]];
// Abaixo disto o percurso fica em pé, como no CSS.
const uprightLimit = 768;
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

    if (![...document.fonts].some((face) => face.family.includes('Oxanium') && face.status === 'loaded')) {
        found.add('fonte não carregou: Oxanium');
    }

    scrollTo({ top: 0, behavior: 'instant' });
    await paint();

    if (root.scrollWidth > root.clientWidth) {
        found.add(`rolagem lateral: ${root.scrollWidth} em ${root.clientWidth} px`);
    }

    // Fica fora da tela de propósito: o atalho, até ter foco.
    const isShown = (node: Element) => {
        const offscreen = node.closest('.pular');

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

    // O trilho é desenhado por borda, e o retângulo dele não diz onde passa a curva: aqui o contorno é percorrido ponto a ponto.
    for (const loop of document.querySelectorAll('.pedido:not(.erro) .volta, .ultima')) {
        const { borderLeftWidth, borderTopWidth, borderRightWidth, borderBottomWidth } = getComputedStyle(loop);
        const isLying = borderLeftWidth === '0px';

        // Em tela estreita a última volta é só um canto, sem curva por cima do texto.
        if (!isLying && (borderTopWidth !== '0px' || borderRightWidth === '0px')) {
            continue;
        }

        const box = loop.getBoundingClientRect();
        const stroke = parseFloat(borderBottomWidth);
        const [length, breadth] = isLying ? [box.width - stroke / 2, box.height - stroke] : [box.height - stroke / 2, box.width - stroke];
        const radius = Math.min(breadth / 2, length);
        const outline: number[][] = [];

        for (let along = 0; along <= length - radius; along++) {
            outline.push([along, 0], [along, breadth]);
        }

        for (let angle = 0; angle <= Math.PI; angle += 1 / Math.max(radius, 1)) {
            outline.push([length - radius + radius * Math.sin(angle), breadth / 2 - (breadth / 2) * Math.cos(angle)]);
        }

        const points = outline.map(([along, across]) => (isLying ? [box.left + along, box.top + stroke / 2 + across] : [box.left + stroke / 2 + across, box.top + along]));
        const gap = stroke / 2 + 4;

        for (const { owner, left, top, right, bottom } of inked) {
            if (points.some(([x, y]) => x > left - gap && x < right + gap && y > top - gap && y < bottom + gap)) {
                found.add(`trilho no texto: ${describe(owner)}`);
            }
        }
    }

    const controls: Box[] = [];

    for (const control of document.querySelectorAll('a[href], button, video')) {
        if (!isShown(control)) {
            continue;
        }

        const box = control.getBoundingClientRect();
        // Link no meio de uma frase tem a altura da linha: é a exceção "inline" da WCAG 2.5.8.
        const isInSentence = getComputedStyle(control).display === 'inline' && control.parentElement!.textContent!.trim() !== control.textContent!.trim();

        const minimum = innerWidth <= 640 && !isSkipLink(control) ? 44 : 24;

        if (!isInSentence && (box.width < 23.99 || box.height < minimum - 0.01)) {
            found.add(`alvo menor que ${minimum} px: ${describe(control)} ${Math.round(box.width)}x${Math.round(box.height)}`);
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

    // Trilho, ponto e linha do nó carregam informação: 3:1 contra o fundo.
    const paper = luminance(getComputedStyle(document.body).backgroundColor);

    for (const mark of document.querySelectorAll('.pedido:not(.erro) .volta, .pedido:not(.erro) .ponto, .ultima')) {
        const style = getComputedStyle(mark);
        const ink = luminance(mark.matches('.ponto') ? style.backgroundColor : style.borderBottomColor);
        const ratio = (Math.max(ink, paper) + 0.05) / (Math.min(ink, paper) + 0.05);

        if (ratio < 3) {
            found.add(`contraste ${ratio.toFixed(2)}, mínimo 3: .${mark.className}`);
        }
    }

    return [...found];
}

async function open(page: Page, url: string, width: number, height: number, theme: 'dark' | 'light', reducedMotion: 'no-preference' | 'reduce') {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({ reducedMotion });
    await page.goto(url);
    await page.evaluate((name) => (document.documentElement.dataset.theme = name), theme);
}

for (const { name, url, links } of pages) {
    for (const [width, height] of sizes) {
        for (const theme of ['dark', 'light'] as const) {
            for (const reducedMotion of ['no-preference', 'reduce'] as const) {
                test(`${name}, ${width} px, ${theme}, movimento ${reducedMotion}`, async ({ page, browserName }) => {
                    await open(page, url, width, height, theme, reducedMotion);
                    await expect(page.locator('nav a:not(.marca)').filter({ visible: true })).toHaveCount(links);
                    const found = await page.evaluate(inspect, reducedMotion === 'reduce');

                    if (process.env.PRINTS && browserName === 'chromium' && reducedMotion === 'reduce') {
                        await page.screenshot({ path: join(process.env.PRINTS, `${name}-${theme}-${width}.png`), fullPage: true });
                    }

                    expect(found).toEqual([]);
                });
            }
        }
    }
}

for (const { name, url } of pages) {
    for (const [width, height] of betweenSizes) {
        test(`${name}, entre um desenho e outro, em ${width}x${height}`, async ({ page, browserName }) => {
            await open(page, url, width, height, 'dark', 'reduce');
            const found = await page.evaluate(inspect, true);

            if (process.env.PRINTS && browserName === 'chromium') {
                await page.screenshot({ path: join(process.env.PRINTS, `${name}-dark-${width}x${height}.png`), fullPage: true });
            }

            expect(found).toEqual([]);
        });
    }
}

for (const [width, height] of [...sizes, [700, 900], [767, 1024]]) {
    test(`primeira dobra em ${width} px: o acerto é o maior elemento e cada volta tem o tamanho do tempo`, async ({ page }) => {
        await open(page, pages[0].url, width, height, 'dark', 'reduce');
        const isUpright = width < uprightLimit;
        const fold = await page.evaluate((side) => ({
            letters: ['h1', 'h2', '.guarda strong', '.acerto strong'].map((name) => parseFloat(getComputedStyle(document.querySelector(name)!).fontSize)),
            sizes: [...document.querySelectorAll('.volta')].map((node) => node.getBoundingClientRect()[side]),
            bottoms: ['.acerto strong', '.direto .volta', '.chamada .botao'].map((name) => document.querySelector(name)!.getBoundingClientRect().bottom),
        }), isUpright ? 'height' as const : 'width' as const);
        const [title, , other, hit] = fold.letters;

        expect(title).toBe(20);
        expect(hit).toBeGreaterThan(other * 1.8);
        expect(hit).toBe(Math.max(...fold.letters));
        width === 1440 && expect(hit).toBeCloseTo(220, 0);
        width === 375 && expect(hit).toBeCloseTo(96, 0);

        [129.7, 0.8, 128.9, 127.7].forEach((time, index) => {
            expect(fold.sizes[index]).toBeCloseTo(index === 1 ? Math.max(isUpright ? 12 : 9, fold.sizes[0] * time / 129.7) : fold.sizes[0] * time / 129.7, 0);
        });

        // No celular deitam-se quatro linhas de texto a mais: ali basta o acerto. No computador, a dobra é das quatro voltas e da ação.
        fold.bottoms.slice(0, width >= 1024 ? 3 : 1).forEach((bottom) => expect(bottom).toBeLessThanOrEqual(height));
    });

    test(`o ponto dá a volta em ${width} px`, async ({ page }) => {
        await open(page, pages[0].url, width, height, 'dark', 'no-preference');

        for (const index of [0, 2, 3]) {
            // Distância do centro do ponto até o cliente e até o fim da volta, no começo, no meio e no fim do trajeto.
            const [start, middle, end] = await page.locator('.pedido').nth(index).evaluate((node, isUpright) => {
                const [animation] = node.querySelector('.ponto')!.getAnimations();
                const { delay, duration } = animation.effect!.getComputedTiming();
                animation.pause();

                return [0, 0.5, 1].map((share) => {
                    animation.currentTime = delay! + Number(duration) * share;
                    const dot = node.querySelector('.ponto')!.getBoundingClientRect();
                    const loop = node.querySelector('.volta')!.getBoundingClientRect();
                    const near = isUpright ? (dot.top + dot.bottom) / 2 - loop.top : (dot.left + dot.right) / 2 - loop.left;
                    const side = isUpright ? (dot.left + dot.right) / 2 - loop.left : (dot.top + dot.bottom) / 2 - loop.top;

                    return { near, far: (isUpright ? loop.height : loop.width) - near, side, breadth: isUpright ? loop.width : loop.height };
                });
            }, width < uprightLimit);

            expect(Math.abs(start.near)).toBeLessThan(6);
            expect(Math.abs(middle.far)).toBeLessThan(6);
            expect(Math.abs(end.near)).toBeLessThan(6);
            expect(Math.abs(start.side - end.side)).toBeGreaterThan(start.breadth - 8);
        }
    });
}

test('um botão pausa, continua e repete o percurso, e some com movimento reduzido', async ({ page }) => {
    await open(page, pages[0].url, 1440, 900, 'dark', 'reduce');
    const button = page.locator('#andamento');
    await expect(button).toBeHidden();

    await open(page, pages[0].url, 1440, 900, 'dark', 'no-preference');
    const count = (state: string) => page.evaluate((name) => document.getElementById('percurso')!.getAnimations({ subtree: true }).filter(({ playState }) => playState === name).length, state);
    await expect(button).toHaveText('Pausar');
    await button.click();
    await expect(button).toHaveText('Continuar');
    expect(await count('running')).toBe(0);
    await button.click();
    await expect(button).toHaveText('Pausar');
    expect(await count('running')).toBeGreaterThan(0);
    await page.evaluate(() => document.getElementById('percurso')!.getAnimations({ subtree: true }).forEach((animation) => animation.finish()));
    await expect(button).toHaveText('Repetir');
    await button.click();
    await expect(button).toHaveText('Pausar');
    expect(await count('running')).toBeGreaterThan(0);
});

test('abre no escuro mesmo com o sistema no claro, troca e lembra a escolha', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await page.goto(pages[0].url);
    const paper = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(await paper()).toBe('rgb(10, 10, 10)');
    await page.getByRole('button', { name: 'Tema claro' }).click();
    expect(await paper()).toBe('rgb(250, 250, 248)');
    await page.reload();
    expect(await paper()).toBe('rgb(250, 250, 248)');
    await page.getByRole('button', { name: 'Tema escuro' }).click();
    expect(await paper()).toBe('rgb(10, 10, 10)');
});

for (const [isAllowed, label] of [[true, 'Copiado'], [false, 'Selecionado']] as const) {
    test(`copiar o comando responde ${label}`, async ({ page }) => {
        await page.addInitScript((allowed) => {
            const clipboard = { writeText: async (text: string) => { if (!allowed) { throw new Error('negado'); } document.documentElement.dataset.copied = text; } };
            Object.defineProperty(navigator, 'clipboard', { value: clipboard, configurable: true });
        }, isAllowed);
        await page.goto(pages[0].url);
        const button = page.locator('.passos .copiavel .botao').first();
        await button.click();
        await expect(button).toHaveText(label);
        const text = await page.evaluate((allowed) => (allowed ? document.documentElement.dataset.copied! : getSelection()!.toString()), isAllowed);
        expect(text.trim()).toBe('git clone https://github.com/edsuuu/edgeling && cd edgeling && go build -trimpath -o edgeling ./cmd/edgeling');
        await expect(button).toHaveText('Copiar');
    });
}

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
        const focus = await page.evaluate(async () => {
            // O WebKit marca o foco e só depois rola até ele: a medida espera o quadro que a pessoa vê.
            await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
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

    test('os quatro pedidos aparecem parados, e os botões que dependem dele não', async ({ page }) => {
        await page.goto(pages[0].url);
        await expect(page.locator('.medida strong').filter({ visible: true })).toHaveText(['129,7 ms', '0,8 ms', '128,9 ms', '127,7 ms']);
        await expect(page.locator('button').filter({ visible: true })).toHaveCount(0);
        await expect(page.locator('.ponto').first()).toHaveCSS('animation-name', 'none');
    });
});

// A prova de que a conferência pega o que promete: cada estrago precisa aparecer com o nome dele.
const damages: [problem: string, style: string, width?: number][] = [
    ['rolagem lateral', 'footer { width: 1200px }'],
    ['texto fora da tela', '.chamada p { flex: none; width: 1200px; max-width: none }'],
    ['texto cortado', '.chamada p { height: 20px; overflow: hidden }'],
    ['texto vaza da caixa', '.botao { width: 60px; white-space: nowrap }'],
    ['palavra partida', '.cabeca h2 { width: 60px; overflow-wrap: anywhere }'],
    ['texto sobreposto', '#nao-entrou .cabeca p { margin-top: -30px }'],
    ['trilho no texto', '.volta { width: 60px !important }'],
    ['trilho no texto', '.volta { width: 50% !important }', 1024],
    ['coberto', '.abertura { position: relative } .abertura::after { content: ""; position: absolute; inset: 0; z-index: 9 }'],
    ['alvo menor que 44 px', '.botao { min-height: 0; padding: 0; line-height: 14px }'],
    ['controle fora da tela', '.botao { position: relative; left: 340px }'],
    ['contraste', '.chamada p { color: #8a8a8a }'],
    ['contraste', '.volta { --cor: #bbb }'],
    ['movimento', 'h1 { animation: chega 9s !important }'],
    ['imagem quebrada', ''],
];

for (const [problem, style, width = 375] of damages) {
    test(`a conferência acusa ${problem}: ${style || 'arquivo'}`, async ({ page }) => {
        await open(page, pages[0].url, width, 812, 'light', 'reduce');

        if (style) {
            await page.addStyleTag({ content: style });
        } else {
            await page.locator('.cenas source').first().evaluate((source: HTMLSourceElement) => (source.srcset = 'data:image/png;base64,AAAA'));
        }

        expect((await page.evaluate(inspect, true)).filter((each) => each.startsWith(problem))).not.toEqual([]);
    });
}
