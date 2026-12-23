#!/usr/bin/env python3
"""Ataques e provas de fora contra o binário de verdade, só com a biblioteca padrão.

Uso: ataques.py BINARIO prova...   (ver PROVAS no fim)
Usa as portas 4150 (origem), 4151 (público) e 4152 (admin) em 127.0.0.1.
"""
import asyncio
import http.client
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PUBLICO, ADMIN, TOKEN = 4151, 4152, "token-de-teste"
MEGA = b"m" * 1_000_000
ENORME = 40 << 20
buscas = Counter()
falhas = []


class Origem(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def do_GET(self):
        buscas[self.path] += 1

        if self.path == "/enorme":
            return self.enorme()

        idioma = self.headers.get("Accept-Language", "")
        corpo = MEGA if self.path.startswith("/grande/") else f"{self.path} {idioma}".encode()

        if self.path == "/frio":
            corpo = b"a" * 8192

        self.send_response(200)
        self.send_header("Cache-Control", "max-age=600")
        self.send_header("Content-Length", str(len(corpo)))

        if self.path == "/idioma":
            self.send_header("Vary", "Accept-Language")

        self.end_headers()

        if self.path == "/frio":
            self.wfile.write(corpo[:4096])
            self.wfile.flush()
            time.sleep(3)
            corpo = corpo[4096:]

        self.wfile.write(corpo)

    def enorme(self):
        """Sem Content-Length, o edgeling só descobre no meio que o corpo passa de max_object_size."""
        self.send_response(200)
        self.send_header("Cache-Control", "max-age=600")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        time.sleep(1)  # para os dois clientes entrarem na mesma busca
        pedaco = b"10000\r\n" + b"e" * 0x10000 + b"\r\n"

        for _ in range(ENORME // 0x10000):
            self.wfile.write(pedaco)

        self.wfile.write(b"0\r\n\r\n")

    def do_POST(self):
        buscas["ambiguo"] += bool(self.headers.get("Transfer-Encoding") and self.headers.get("Content-Length"))

        # Sem ler o corpo, o resto dele viraria o começo do próximo pedido na conexão reaproveitada.
        if self.headers.get("Transfer-Encoding") == "chunked":
            while tamanho := int(self.rfile.readline(), 16):
                self.rfile.read(tamanho + 2)

            self.rfile.readline()
        else:
            self.rfile.read(int(self.headers.get("Content-Length", 0)))

        self.do_GET()

    def log_message(self, *args):
        pass


class Servidor(ThreadingHTTPServer):
    request_queue_size = 512
    daemon_threads = True


def confere(nome, passou, detalhe):
    print(f"{'ok    ' if passou else 'FALHOU'} {nome}: {detalhe}", flush=True)

    if not passou:
        falhas.append(nome)


def pede(caminho, cabecalhos=None, host="site.test", conexao=None, metodo="GET", porta=PUBLICO, espera=30):
    propria = conexao is None
    conexao = conexao or http.client.HTTPConnection("127.0.0.1", porta, timeout=espera)
    conexao.request(metodo, caminho, headers={"Host": host, **(cabecalhos or {})})
    resposta = conexao.getresponse()
    corpo = resposta.read()

    if propria:
        conexao.close()

    return resposta.status, resposta.headers.get("Cache-Status", ""), corpo


def cru(pedido):
    """Manda bytes como estão e devolve tudo o que voltar até o edgeling fechar ou calar."""
    with socket.create_connection(("127.0.0.1", PUBLICO), timeout=3) as soquete:
        soquete.sendall(pedido)
        recebido = b""

        try:
            while parte := soquete.recv(65536):
                recebido += parte
        except socket.timeout:  # no Python 3.9 do macOS ainda não é TimeoutError
            pass

    return recebido


def linhas_de_status(resposta):
    return [linha.decode() for linha in resposta.split(b"\r\n") if linha.startswith(b"HTTP/1.")]


def metrica(prefixo):
    _, _, corpo = pede("/metrics", porta=ADMIN, host="127.0.0.1")

    return sum(float(l.rsplit(" ", 1)[1]) for l in corpo.decode().splitlines() if l.startswith(prefixo))


def memoria(processo):
    saida = subprocess.run(["ps", "-o", "rss=", "-p", str(processo.pid)], capture_output=True, text=True)

    return int(saida.stdout) // 1024


def em_paralelo(total, trabalho, trabalhadores=8):
    """Divide os índices entre threads, cada uma com a própria conexão mantida aberta."""
    def fatia(inicio):
        conexao = http.client.HTTPConnection("127.0.0.1", PUBLICO, timeout=30)
        resultados = [trabalho(i, conexao) for i in range(inicio, total, trabalhadores)]
        conexao.close()

        return resultados

    with ThreadPoolExecutor(trabalhadores) as executor:
        return [r for parte in executor.map(fatia, range(trabalhadores)) for r in parte]


async def cliente(atraso, inicio):
    await asyncio.sleep(atraso)
    leitor, escritor = await asyncio.open_connection("127.0.0.1", PUBLICO)
    escritor.write(b"GET /frio HTTP/1.1\r\nHost: site.test\r\nConnection: close\r\n\r\n")
    primeiro = await leitor.read(1)
    primeiro_byte = time.monotonic() - inicio
    resposta = primeiro + await leitor.read()

    return primeiro_byte, time.monotonic() - inicio, resposta.partition(b"\r\n\r\n")[2]


def coalescencia(_):
    async def todos():
        inicio = time.monotonic()

        return await asyncio.gather(*(cliente(i / 2000, inicio) for i in range(1000)))

    respostas = asyncio.run(todos())
    completas = sum(corpo == b"a" * 8192 for _, _, corpo in respostas)
    ultimo_primeiro_byte = max(r[0] for r in respostas)
    primeiro_fim = min(r[1] for r in respostas)
    confere("1000 pedidos simultâneos a um recurso frio", buscas["/frio"] == 1 and completas == 1000,
            f"origem={buscas['/frio']}, corpos completos={completas}")
    confere("seguidores recebem antes de o líder terminar", ultimo_primeiro_byte < primeiro_fim,
            f"último primeiro byte em {ultimo_primeiro_byte:.2f}s, primeira resposta completa em {primeiro_fim:.2f}s")


def cliente_parado(_):
    parado = socket.create_connection(("127.0.0.1", PUBLICO))
    parado.sendall(b"GET /enorme HTTP/1.1\r\nHost: site.test\r\n\r\n")
    time.sleep(0.3)
    inicio = time.monotonic()

    try:
        status, cache, corpo = pede("/enorme", espera=90)
    except OSError as erro:
        status, cache, corpo = 0, repr(erro), b""

    tempo = time.monotonic() - inicio
    parado.close()
    confere("um cliente que não lê não prende os outros da mesma busca",
            status == 200 and len(corpo) == ENORME and "collapsed" in cache and buscas["/enorme"] == 1 and tempo < 75,
            f"status={status}, recebidos={len(corpo)} de {ENORME}, em {tempo:.0f}s, origem={buscas['/enorme']}, Cache-Status={cache!r}")


def ssrf(_):
    status, cache, _ = pede("/interno", host="local.test")
    bloqueadas = metrica("edgeling_origin_blocked_total")
    confere("origem por nome que resolve para loopback", status == 502 and not buscas["/interno"] and bloqueadas == 1,
            f"status={status}, Cache-Status={cache!r}, origem={buscas['/interno']}, bloqueadas={bloqueadas:.0f}")

    for nome, pedido, esperado in (
        ("CONNECT", b"CONNECT 127.0.0.1:4152 HTTP/1.1\r\nHost: site.test\r\n", "405"),
        ("alvo em forma absoluta", b"GET http://127.0.0.1:4152/metrics HTTP/1.1\r\nHost: site.test\r\n", "400"),
    ):
        linhas = linhas_de_status(cru(pedido + b"Connection: close\r\n\r\n"))
        confere(nome, bool(linhas) and esperado in linhas[0], str(linhas))


def host_com_espaco(_):
    for host in (b"site.test evil.test", b"site .test", b"site.test\tevil.test", b"site.test\r\nHost: evil.test"):
        linhas = linhas_de_status(cru(b"GET /espaco HTTP/1.1\r\nHost: " + host + b"\r\nConnection: close\r\n\r\n"))
        confere(f"Host {host!r}", len(linhas) == 1 and "400" in linhas[0], str(linhas))

    confere("nada chegou à origem", not buscas["/espaco"], f"origem={buscas['/espaco']}")


def transfer_encoding(_):
    corpo = b"0\r\n\r\n"

    for nome, cabecalho in (
        ("duas linhas Transfer-Encoding", b"Transfer-Encoding: chunked\r\nTransfer-Encoding: chunked"),
        ("chunked, chunked", b"Transfer-Encoding: chunked, chunked"),
        ("identity e chunked", b"Transfer-Encoding: identity\r\nTransfer-Encoding: chunked"),
        ("espaço antes dos dois-pontos", b"Transfer-Encoding : chunked"),
    ):
        linhas = linhas_de_status(cru(b"POST /te HTTP/1.1\r\nHost: site.test\r\n" + cabecalho + b"\r\n\r\n" + corpo))
        confere(nome, bool(linhas) and linhas[0].split()[1] in ("400", "501"), str(linhas))

    confere("nada chegou à origem", not buscas["/te"], f"origem={buscas['/te']}")

    resto = b"0\r\n\r\nGET /depois HTTP/1.1\r\nHost: site.test\r\n\r\n"
    resposta = cru(b"POST /te-cl HTTP/1.1\r\nHost: site.test\r\nContent-Length: " + str(len(resto)).encode() +
                   b"\r\nTransfer-Encoding: chunked\r\n\r\n" + resto)
    confere("a origem recebe um enquadramento só", buscas["ambiguo"] == 0, f"pedidos à origem com os dois cabeçalhos={buscas['ambiguo']}")
    confere("Content-Length junto de chunked: fecha a conexão depois de responder (RFC 9112 §6.1)",
            resposta.count(b"HTTP/1.1 ") == 1,
            f"respostas na mesma conexão={resposta.count(b'HTTP/1.1 ')}, segundo pedido levado à origem={buscas['/depois']}")


def variantes(processo):
    antes = memoria(processo)

    def um(i, conexao):
        idioma = f"x-{i}"
        status, _, corpo = pede("/idioma", {"Accept-Language": idioma}, conexao=conexao)

        return status == 200 and corpo == f"/idioma {idioma}".encode()

    certas = sum(em_paralelo(10_000, um))
    objetos = metrica("edgeling_store_objects")
    confere("10.000 variantes de Accept-Language", certas == 10_000 and objetos <= 64,
            f"respostas com o próprio idioma={certas}, objetos guardados={objetos:.0f}, "
            f"memória {antes} -> {memoria(processo)} MB")


def inventados(processo):
    pede("/inventado")
    antes, objetos_antes = memoria(processo), metrica("edgeling_store_objects")

    def um(i, conexao):
        status, cache, _ = pede("/inventado", {f"X-Inventado-{i}": "1"}, conexao=conexao)

        return status == 200 and "fwd=bypass" in cache

    diretas = sum(em_paralelo(10_000, um))
    objetos = metrica("edgeling_store_objects")
    _, _, texto = pede("/metrics", porta=ADMIN, host="127.0.0.1")
    _, cache, _ = pede("/inventado")
    confere("10.000 cabeçalhos inventados", diretas == 10_000 and objetos == objetos_antes and "hit" in cache,
            f"passagens diretas={diretas}, objetos={objetos:.0f}, linhas em /metrics={len(texto.splitlines())}, "
            f"memória {antes} -> {memoria(processo)} MB, pedido limpo={cache!r}")


def token_errado(_):
    pede("/token")
    conexao = http.client.HTTPConnection("127.0.0.1", ADMIN, timeout=30)
    status = Counter()

    for i in range(2000):
        conexao.request("POST", "/purge", body='{"all":true}', headers={"Authorization": f"Bearer errado-{i}"})
        resposta = conexao.getresponse()
        resposta.read()
        status[resposta.status] += 1

    conexao.close()
    _, cache, _ = pede("/token")
    saude, _, _ = pede("/healthz", porta=ADMIN, host="127.0.0.1")
    confere("purge com token errado em laço", status == {401: 2000} and "hit" in cache and saude == 200,
            f"status={dict(status)}, objeto depois={cache!r}, healthz={saude}, "
            f"purges contados={metrica('edgeling_purges_total'):.0f}")


def disco(_):
    maior = [0]
    parar = threading.Event()

    def mede():
        while not parar.is_set():
            total = 0

            for pasta, _, arquivos in os.walk("cache"):
                for nome in arquivos:
                    try:
                        total += 0 if nome == "purge.log" else os.path.getsize(os.path.join(pasta, nome))
                    except FileNotFoundError:
                        pass

            maior[0] = max(maior[0], total)
            time.sleep(0.005)

    # Na ordem em que terminam, que não é a dos números: cada conexão anda no seu ritmo.
    guardados = []

    def um(i, conexao):
        _, cache, corpo = pede(f"/grande/{i}", conexao=conexao)

        if "stored" in cache:
            guardados.append(i)

        return len(corpo) == len(MEGA)

    medidor = threading.Thread(target=mede)
    medidor.start()
    certas = sum(em_paralelo(200, um, trabalhadores=50))
    parar.set()
    medidor.join()
    recentes = sum("hit" in pede(f"/grande/{i}")[1] for i in reversed(guardados[-10:]))
    confere("200 MB em cache de 50 MB com 50 buscas simultâneas", certas == 200 and maior[0] <= 50_000_000,
            f"respostas inteiras={certas}, maior tamanho visto em cache/={maior[0] / 1e6:.1f} MB")
    confere("os mais recentes continuam em cache", recentes >= 8,
            f"{recentes} dos 10 últimos guardados em hit, {len(guardados)} guardados")


def origem_fora(_, servidor):
    # Sem conexão mantida aberta: depois do server_close a origem tem de estar mesmo fora.
    Origem.protocol_version = "HTTP/1.0"
    pede("/guardado")
    servidor.shutdown()
    servidor.server_close()
    status, cache, _ = pede("/nunca-pedido")
    confere("origem fora, sem cópia", status in (502, 504) and cache.startswith("edgeling"), f"status={status}, Cache-Status={cache!r}")
    status, cache, _ = pede("/guardado")
    confere("origem fora, com cópia fresca", status == 200 and "hit" in cache, f"status={status}, Cache-Status={cache!r}")


PROVAS = {
    "coalescencia": coalescencia,
    "parado": cliente_parado,
    "ssrf": ssrf,
    "host": host_com_espaco,
    "transfer-encoding": transfer_encoding,
    "idiomas": variantes,
    "inventados": inventados,
    "token": token_errado,
    "disco": disco,
    "origem-fora": origem_fora,
}


def main():
    if len(sys.argv) < 3 or any(nome not in PROVAS for nome in sys.argv[2:]):
        sys.exit(__doc__ + "\nProvas: " + " ".join(PROVAS))

    binario = os.path.abspath(sys.argv[1])

    for nome in sys.argv[2:]:
        buscas.clear()
        pasta = tempfile.mkdtemp(prefix="edgeling-", dir="/tmp")
        os.chdir(pasta)

        with open("admin.token", "w") as arquivo:
            arquivo.write(TOKEN)

        with open("edgeling.toml", "w") as arquivo:
            arquivo.write(f"""[server]
http = "127.0.0.1:{PUBLICO}"
admin = "127.0.0.1:{ADMIN}"
admin_token_file = "admin.token"

[cache]
dir = "cache"
max_size = "50MB"
max_object_size = "2MB"

[[site]]
hosts = ["site.test"]
origin = "http://127.0.0.1:4150"

[[site]]
hosts = ["local.test"]
origin = "http://localhost:4150"
""")

        servidor = Servidor(("127.0.0.1", 4150), Origem)
        threading.Thread(target=servidor.serve_forever, daemon=True).start()

        with open("edgeling.log", "w") as log:
            processo = subprocess.Popen([binario, "run", "-c", "edgeling.toml"], stdout=log, stderr=log)

        try:
            for _ in range(100):
                try:
                    pede("/healthz", porta=ADMIN, host="127.0.0.1")
                    break
                except OSError:
                    time.sleep(0.1)

            PROVAS[nome](processo, servidor) if nome == "origem-fora" else PROVAS[nome](processo)
            confere(f"o edgeling continua de pé depois de '{nome}'", processo.poll() is None, f"pid ativo={processo.poll() is None}")
        finally:
            processo.terminate()
            processo.wait(timeout=30)
            servidor.shutdown()
            servidor.server_close()
            os.chdir("/")
            shutil.rmtree(pasta)

    sys.exit(1 if falhas else 0)


main()
