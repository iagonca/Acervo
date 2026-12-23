# Desenvolvimento

O Acervo é o app do Windows que fica na bandeja, perto do relógio. Na primeira vez que a pessoa o abre, ele se copia para a pasta do usuário e abre um assistente no navegador, que baixa o yt-dlp, o Deno e o ffmpeg. Depois disso ele sincroniza as homilias no horário escolhido, oferece uma tela para baixar vídeos com as opções do yt-dlp e procura versões novas de si mesmo e do yt-dlp uma vez por semana. A interface é uma página local aberta no navegador padrão. O site e o manual estão em [`site/`](../site/).

## Como as partes se encaixam

```text
cmd/acervo/            main: lê as flags e chama app.Run
cmd/sign/              cria a chave que assina as versões e assina com ela, no Mac
internal/app/          montagem: instância única, autoinstalação, bandeja, instalador de componentes
internal/ui/           servidor local, sessão, templates, SSE e as telas
internal/homilies/     regras das homilias: numeração, seleção, estado, calendário litúrgico, relatórios
internal/modules/      o que as telas controlam: homilies (agendador e ações) e downloader (fila)
internal/ytdlp/        linha de comando do yt-dlp: argumentos, opções permitidas, leitura da saída
internal/upgrade/      verificação semanal (e sob demanda) do app e do yt-dlp
internal/update/       releases públicas do GitHub, versões e troca do executável
internal/signing/      assinatura das versões e a chave pública embutida
internal/install/      yt-dlp, Deno, ffmpeg, chave Run, atalho, migração da tarefa agendada antiga
internal/migrate/      cópia de segurança e limpeza de quem vem da versão em Python
internal/…             config, schedule, components, process, paths, dialog, instance, tray, shell, events
```

O yt-dlp roda como subprocesso. No Windows, cada um entra num Job Object, e por isso cancelar um download encerra também o ffmpeg que ele abriu.

No PC, tudo fica em `%LOCALAPPDATA%\Acervo\`: o executável, o `config.json`, `tools\` (yt-dlp, Deno e ffmpeg), `services\homilies\config.json` (a configuração das homilias, no lugar em que sempre esteve), `downloader\` (histórico, predefinições e registro do que já foi baixado), `backup\` e `logs\desktop.log`. O estado das homilias continua em `%LOCALAPPDATA%\HomiliasSync\`, o mesmo lugar da instalação antiga.

### Quem vem da versão em Python

Na primeira abertura, antes de gravar qualquer coisa, o app copia para `backup\` os arquivos de configuração, o estado das homilias, o histórico, as predefinições e o registro de baixados. Se todos puderem ser lidos, ele apaga o Python embutido, os serviços e o token do GitHub da versão anterior. Se algum não puder, nada é apagado, e as páginas mostram qual foi. O yt-dlp oficial é baixado logo em seguida, sem passar pelo assistente.

### Comportamentos que valem saber

A biblioteca de homilias é paginada no servidor, com 100 linhas por vez. A busca e o filtro de situação também rodam no servidor. Como cada leitura da biblioteca varre a pasta, a busca e a troca de página reaproveitam a última leitura. A pasta só é lida de novo quando a página abre, depois de cada ação na tabela e quando uma sincronização termina.

A sincronização interrompida pela pessoa conta como a do dia, porque senão o agendador a dispararia de novo no minuto seguinte. Já a sincronização que o fechamento do app interrompeu não conta e roda de novo quando o app abrir. Se a sincronização agendada nem chega a começar (o yt-dlp ainda não foi instalado, por exemplo), ela aparece como falha e o agendador espera uma hora antes de tentar de novo.

Uma versão nova do yt-dlp é instalada ao lado da anterior e vale a partir da próxima execução, sem esperar as que estão rodando. Antes, o app confere a assinatura do projeto e o SHA-256 e roda o programa uma vez. Só entram versões publicadas há pelo menos três dias, a não ser que a versão em uso pare de funcionar. Se ele não rodar, a versão fica recusada até o app reabrir, e a anterior continua em uso. Uma versão nova do app que não sobe em 20 segundos é desfeita, e o app volta para a anterior.

## Testes

O `.devcontainer` traz o Go na versão certa e monta só esta pasta. Sem o VS Code, o mesmo container roda pelo terminal:

```bash
docker run --rm -v "$PWD":/w:ro -w /w -v go-cache:/go/pkg golang@sha256:8d48e12ec56735e9358640898b9d9b9fcca110612ed8a5567438c0a1baa24e66 \
  sh -c 'go vet ./... && GOOS=windows go vet ./... && go test -race ./...'
```

Os testes com o yt-dlp e o ffmpeg de verdade só rodam com `ACERVO_YTDLP` apontando para o yt-dlp e o ffmpeg no PATH. Eles usam um servidor local, sem ir ao YouTube. O CI os roda num Windows.

Para abrir o app inteiro no Mac (a bandeja do macOS precisa de CGO, que vem com o Xcode):

```bash
go build -o /tmp/acervo ./cmd/acervo
ACERVO_HOME=/tmp/acervo-home /tmp/acervo
```

`ACERVO_HOME` troca a pasta do app. O yt-dlp, o Deno e o ffmpeg vêm do PATH, então precisam estar instalados no Mac. A versão `dev` (build sem `-ldflags`) não se autoinstala nem procura atualizações.

O código que só existe no Windows (Job Object, registro, atalho, tarefa agendada antiga, seletor de pasta, avisos e mutex) compila e passa no `go vet` com `GOOS=windows`, mas só roda de verdade num Windows. O roteiro de teste mais abaixo cobre essas partes.

## Site e manual

A pasta `site/` vai inteira para o GitHub Pages quando uma versão é publicada, com o `Acervo.exe`, a versão e o SHA-256 dela. Para publicar uma correção só do site, use **Run workflow** em Actions → Site.

As imagens mostram as telas de verdade, com dados inventados. Este teste grava cada tela como uma página solta na pasta indicada:

```bash
ACERVO_SCREENS=/tmp/telas go test -count=1 -run TestExportScreens ./internal/ui
```

Abra as páginas no navegador, fotografe e salve em `site/imagens/`. Depois de mudar o manual, rode `.github/scripts/manual-pdf.sh` para refazer o PDF.

## Build e releases

`.github/scripts/package.sh <versão> dist` gera `dist/Acervo.exe` e o `.sha256` ao lado, com o mesmo resultado em qualquer máquina. O CI faz isso a cada push e guarda o executável como artifact (`Acervo-exe`) por 14 dias.

O app só instala uma versão assinada com a chave do Acervo, mais nova que a atual. Ele confere a assinatura ao baixar e de novo logo antes da troca. A chave privada nunca vai para o GitHub.

### Criar a chave

Isso é feito uma única vez, no Mac de quem publica, antes da primeira versão:

```bash
go run ./cmd/sign keygen
```

A chave fica no Acesso às Chaves com o nome "Acervo: chave de assinatura", e a parte pública em `internal/signing/public_key.txt`, que entra num commit. Guarde uma cópia da chave num gerenciador de senhas: no Acesso às Chaves, abra o item e marque **Mostrar senha**. Sem ela, os apps instalados não aceitam mais versões novas e precisam ser reinstalados à mão. Enquanto `public_key.txt` estiver vazio, o app recusa qualquer versão.

### Publicar uma versão

1. Crie e envie a tag `vX.Y.Z`. O GitHub Actions roda os testes e monta um rascunho da release.
2. Rode `.github/scripts/publish.sh vX.Y.Z`, com o Docker aberto. Ele compila a tag num container, confere que o executável é idêntico ao do rascunho, assina e publica. O macOS pede a senha para ler a chave: escolha **Permitir**, porque **Permitir Sempre** dispensaria a pergunta para qualquer programa.

### Trocar a versão do Deno ou do ffmpeg

As versões ficam em `internal/install/tool.go`, com o endereço e o SHA-256. O do Deno é o publicado na release dele, e o do ffmpeg está em gyan.dev. Prefira versões com alguns dias de publicação.

## Roteiro de teste no Windows

O executável pode vir do artifact do CI antes de existir uma release. Quando algo falhar, o registro fica em `%LOCALAPPDATA%\Acervo\logs\desktop.log`.

### Instalação

1. Baixe o `Acervo.exe` e abra direto da pasta Downloads. O SmartScreen avisa que o app não é reconhecido. Clique em **Mais informações → Executar assim mesmo**. O esperado é que o app se copie para `%LOCALAPPDATA%\Acervo\Acervo.exe`, crie o atalho **Acervo** no Menu Iniciar, grave o valor `Acervo` em `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` e abra o navegador no assistente.
2. Se a tarefa agendada do sincronizador antigo existir, o assistente mostra a pasta dela. Importe com "Remover a tarefa agendada antiga" marcado e confira no Agendador de Tarefas que ela sumiu.
3. Em componentes, clique em **Instalar** e acompanhe o progresso do yt-dlp, do Deno e do ffmpeg.
4. Na pasta das homilias, use **Escolher…** e confira que abre o seletor de pastas do Windows. Depois vêm a playlist (**Verificar** mostra o título e o total), o ponto de partida, se ele aparecer, e o horário.

### Uso

5. Na bandeja, o ícone aparece, a dica mostra a última homilia, o clique simples abre a interface e o menu do botão direito tem todos os itens.
6. Clique em **Sincronizar agora** na tela inicial. O ícone muda enquanto roda, o registro em Homilias → Registro acompanha a execução e os arquivos de status aparecem na pasta.
7. Na biblioteca, busque por um número e por uma data, filtre por situação e passe pelas páginas com **Anterior** e **Próxima**. Use "Na pasta" num item baixado (o Explorer deve abrir com o arquivo selecionado) e "Ignorar" ou "Deixar de ignorar" num item.
8. Em Baixar vídeos, confira que o formato já vem em MP4. Cole dois links curtos, escolha "Só áudio (MP3)", troque a pasta com **Escolher…**, baixe e abra um arquivo pelo botão **Abrir**. Num outro lote, cancele no meio e confira no Gerenciador de Tarefas que nenhum `yt-dlp.exe` ou `ffmpeg.exe` ficou para trás.
9. Marque o horário para dali a dois minutos e espere a sincronização disparar sozinha.

### Início com o Windows e instância única

10. Saia pela bandeja e abra de novo pelo atalho do Menu Iniciar. Com o app aberto, clique no atalho outra vez. Ele deve só abrir a interface, sem um segundo ícone.
11. Reinicie o PC. O Acervo sobe sozinho na bandeja, sem abrir o navegador.

### Atualizações

Estes passos dependem de publicar versões novas.

12. Com um yt-dlp desatualizado em `tools\ytdlp`, clique em **Configurações → Atualizações → Procurar agora**. A versão nova é instalada, a tela mostra o número dela e a pasta da anterior continua lá.
13. Publique uma versão nova do app, assinada pelo `publish.sh`. Aparece o aviso "Reiniciar agora". Ao reiniciar, a interface volta em alguns segundos pelo ícone da bandeja e o rodapé mostra a versão nova. Se ela não subir em 20 segundos, o app volta sozinho para a anterior.

### Quem vem da versão em Python

14. Num PC com a versão antiga instalada, abra o `Acervo.exe` novo com o antigo ainda aberto. Um aviso perto do relógio pede para sair do antigo. Saia dele pela bandeja e abra o arquivo de novo.
15. Confira que a biblioteca, o horário, as predefinições e o histórico continuam iguais, que `backup\` tem as cópias, que `python\` e `github-token.bin` sumiram e que o yt-dlp aparece em Atualizações depois de alguns instantes.

### Desinstalação

16. Em **Configurações → Desinstalar**, digite DESINSTALAR. O app fecha, o atalho e o valor da chave Run somem, e a pasta `%LOCALAPPDATA%\Acervo` é apagada alguns segundos depois. As homilias, os vídeos baixados e `%LOCALAPPDATA%\HomiliasSync` continuam onde estavam.
