# Acervo

O Acervo é um programa gratuito para Windows que guarda no computador as homilias publicadas numa playlist do YouTube. No horário escolhido, ele confere a playlist, baixa o que houver de novo e numera os arquivos em sequência. Também baixa outros vídeos, playlists e canais, a partir de links colados.

![Tela inicial do Acervo](site/imagens/inicio.webp)

## Instalar

Baixe o `Acervo.exe` em [iagonca.github.io/Acervo](https://iagonca.github.io/Acervo/) ou nas [releases](https://github.com/iagonca/Acervo/releases). Funciona no Windows 10 e 11 de 64 bits, sem senha de administrador. O Windows mostra um aviso na primeira vez, porque o programa não tem um certificado comercial: clique em **Mais informações** e em **Executar assim mesmo**. O [manual](https://iagonca.github.io/Acervo/manual/) explica o resto.

A playlist que vem preenchida é a de homilias diárias para a qual o app foi feito, e pode ser trocada. A numeração e o aviso de dias faltando dependem de títulos no formato `Homilia 4af 17 STC - Assunto`, com o dia da semana, o número da semana e o tempo litúrgico.

## Como funciona

O programa é escrito em Go e fica na bandeja do Windows. As telas abrem no navegador, servidas pelo próprio programa num endereço local que muda a cada início. Quem baixa os vídeos é o [yt-dlp](https://github.com/yt-dlp/yt-dlp) oficial, com o Deno e o ffmpeg, instalados na primeira abertura.

O Acervo não tem cadastro nem coleta dados de uso. Ele se conecta ao YouTube, ou ao site do link colado, e ao GitHub, de onde vêm as atualizações. As versões são assinadas, e o app recusa as que não tiverem a assinatura. O [SECURITY.md](SECURITY.md) descreve as proteções e como relatar uma falha.

## Desenvolver

[`docs/desenvolvimento.md`](docs/desenvolvimento.md) explica a organização do código, os testes e a publicação. [`docs/decisoes.md`](docs/decisoes.md) registra por que o projeto é assim. Os identificadores ficam em inglês; comentários, registros e textos da interface, em português.

## Licença

[GPL-3.0](LICENSE). As licenças do código de terceiros que vai no executável estão em [`docs/licencas-de-terceiros.txt`](docs/licencas-de-terceiros.txt). O yt-dlp, o Deno e o ffmpeg são programas separados, com licenças próprias.

O Acervo não tem ligação com o YouTube nem com o Google. Baixe apenas o que você tem direito de guardar.
