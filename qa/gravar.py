#!/usr/bin/env python3
"""Grava a saída de um comando num pty, com tempos, no formato asciicast v2.

Uso: gravar.py saida.cast -- comando [argumentos...]
"""
import codecs
import fcntl
import json
import os
import pty
import struct
import sys
import termios
import time

COLUNAS, LINHAS = 100, 30


def main() -> None:
    if len(sys.argv) < 4 or sys.argv[2] != "--":
        sys.exit(__doc__)

    destino, comando = sys.argv[1], sys.argv[3:]
    pid, terminal = pty.fork()

    if pid == 0:
        fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", LINHAS, COLUNAS, 0, 0))
        os.environ["TERM"] = "xterm-256color"
        os.execvp(comando[0], comando)

    decodificador = codecs.getincrementaldecoder("utf-8")(errors="replace")
    inicio = time.monotonic()

    with open(destino, "w", encoding="utf-8") as arquivo:
        cabecalho = {"version": 2, "width": COLUNAS, "height": LINHAS, "timestamp": int(time.time())}
        arquivo.write(json.dumps(cabecalho) + "\n")

        while True:
            try:
                dados = os.read(terminal, 65536)
            except OSError:  # no Linux o fim do pty chega como erro
                break

            if not dados:
                break

            os.write(sys.stdout.fileno(), dados)
            texto = decodificador.decode(dados)

            if texto:
                arquivo.write(json.dumps([round(time.monotonic() - inicio, 3), "o", texto]) + "\n")

    sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))


main()
