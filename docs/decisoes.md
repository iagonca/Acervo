# Decisões do projeto

Este documento registra por que o Acervo é como é. O funcionamento de cada parte está em [`desenvolvimento.md`](desenvolvimento.md).

## O que não pode acontecer

- Mudar o número ou o nome de uma homilia que já está na pasta.
- Baixar de novo a coleção que já existe.
- Tratar uma lista incompleta da playlist como se fosse completa.

## Go, com o yt-dlp separado

A primeira versão juntava Go e Python, e precisava de `pip` no computador da pessoa e de três releases. Hoje há uma linguagem, um executável e poucas dependências. Em troca, o app precisa ler a saída do yt-dlp, e só o pacote `internal/ytdlp` conhece essa linha de comando. Rust com Tauri também foi considerado: daria uma janela própria, com mais dependências.

O yt-dlp sempre roda com `--ignore-config`, os links vão depois de `--` e o processo recebe só as variáveis de ambiente de que precisa. O progresso e o arquivo final saem em JSON. Do texto comum, o app só interpreta a mensagem de vídeo já registrado e as de erro.

## Homilias

- O próximo número vem da pasta: o maior mais um. Números com letra, como `1558a`, não deslocam os outros.
- A busca olha as 120 posições mais recentes e para, sem baixar nada, se houver mais de 30 novidades.
- Uma lista com menos vídeos do que o YouTube declara interrompe a sincronização.
- O download acontece numa pasta local, e só o arquivo pronto vai para a pasta das homilias, que costuma estar no OneDrive.
- O estado é gravado depois de cada vídeo.
- Se a pasta das homilias sumir, a sincronização para. Recriá-la vazia faria a numeração recomeçar em 0001.
- Um pedido de confirmação de robô ou um limite de acessos do YouTube interrompe a sincronização sem gastar as tentativas de cada vídeo.

## Interface no navegador

As telas são HTML servido pelo próprio app, sem CDN. Isso evita um motor de janelas e deixa o app rodar no Mac durante o desenvolvimento.

O endereço é um nome sorteado, `<sorteio>.localhost`. Cookies ignoram a porta, e em `127.0.0.1` outro programa com uma página local receberia o da sessão. A ação de abrir arquivos só aceita vídeos, áudios e legendas. Os relatórios gravados na pasta das homilias não mostram mensagens de erro, porque elas trazem caminhos com o nome da pessoa.

A cor da faixa de cada homilia é a do tempo litúrgico: verde, roxo ou dourado. O azul fica para as ações.

## Atualizações

As versões do app vêm das releases públicas, sem login. O GitHub monta um rascunho, e a assinatura é feita fora dele: o `publish.sh` compila a mesma tag, confere que o resultado é idêntico e só então assina. Assim, invadir a conta do GitHub não basta para mandar uma versão falsa a quem já tem o app. A assinatura cobre a versão e o conteúdo, para uma versão antiga não voltar com um número maior.

O Deno e o ffmpeg mudam junto com o app. O yt-dlp é atualizado à parte, porque o YouTube muda com frequência. Uma versão nova dele espera três dias, tempo para um comprometimento ser notado. A espera é dispensada depois de três execuções seguidas em que o yt-dlp pede para ser atualizado ou o site responde com o erro 403.

A assinatura do yt-dlp é OpenPGP, que não existe na biblioteca padrão do Go. Como o projeto publica um formato só, uma assinatura RSA, o app a confere com cerca de 40 linhas, sem dependência nova. Se o yt-dlp trocar de chave, ele para de se atualizar até sair uma versão do app com a chave nova.
