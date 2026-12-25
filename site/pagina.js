// Tema, andamento do percurso e botões de copiar. A página e o design system usam este arquivo.
// Entra no <head> para o tema guardado valer antes do primeiro quadro. Sem ele, tudo aparece escuro, inteiro e parado.
const root = document.documentElement;
const themeKey = 'edgeling-tema';

root.classList.add('vivo');

// Com o armazenamento bloqueado, o tema troca e dura até fechar a aba.
try {
    if (localStorage.getItem(themeKey) === 'light') {
        root.dataset.theme = 'light';
    }
} catch {}

function setUpTheme(button) {
    const showLabel = () => (button.textContent = root.dataset.theme === 'light' ? 'Tema escuro' : 'Tema claro');

    button.addEventListener('click', () => {
        root.dataset.theme = root.dataset.theme === 'light' ? 'dark' : 'light';
        showLabel();

        try {
            localStorage.setItem(themeKey, root.dataset.theme);
        } catch {}
    });

    showLabel();
    button.hidden = false;
}

// Um botão só: pausa, continua e, no fim, repete.
function setUpProgress(button, path) {
    const animations = () => path.getAnimations({ subtree: true });
    const isIn = (state) => animations().some(({ playState }) => playState === state);
    const showLabel = () => (button.textContent = isIn('paused') ? 'Continuar' : isIn('running') ? 'Pausar' : 'Repetir');
    const watch = () => {
        Promise.all(animations().map(({ finished }) => finished)).then(showLabel, () => {});
        showLabel();
    };

    button.addEventListener('click', () => {
        const isRunning = isIn('running');
        const isPaused = isIn('paused');

        for (const animation of animations()) {
            if (isRunning) {
                animation.playState === 'running' && animation.pause();
            } else if (!isPaused || animation.playState === 'paused') {
                animation.play();
            }
        }

        watch();
    });

    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    const showButton = () => {
        button.hidden = motion.matches;
        watch();
    };

    motion.addEventListener('change', showButton);
    showButton();
}

function setUpCopy(button) {
    const source = button.parentElement.querySelector('pre');

    button.hidden = false;
    button.addEventListener('click', async () => {
        try {
            await navigator.clipboard.writeText(source.textContent);
            button.textContent = 'Copiado';
        } catch {
            // Sem permissão, o texto fica selecionado para a pessoa copiar pelo teclado.
            getSelection().selectAllChildren(source);
            button.textContent = 'Selecionado';
        }

        setTimeout(() => (button.textContent = 'Copiar'), 2000);
    });
}

document.addEventListener('DOMContentLoaded', () => {
    setUpTheme(document.getElementById('tema'));
    setUpProgress(document.getElementById('andamento'), document.getElementById('percurso'));
    document.querySelectorAll('[data-copiar]').forEach(setUpCopy);
});
