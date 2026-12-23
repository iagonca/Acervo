# Segurança

## Relatar uma falha

Use o [relato privado do GitHub](https://github.com/iagonca/Acervo/security/advisories/new). Conte o que acontece, como reproduzir e em que versão. Não abra uma issue pública antes de a correção sair. O projeto é mantido por uma pessoa, no tempo livre, e só a versão mais recente recebe correções.

## O que o app protege

- **Atualizações do app.** Cada versão é assinada com Ed25519. A assinatura cobre o número da versão e o conteúdo, e é conferida ao baixar e antes da troca do executável. A chave privada não fica no GitHub.
- **Programas baixados.** O Deno e o ffmpeg têm versão e SHA-256 fixados no código. O yt-dlp é conferido pela assinatura do projeto e pelo SHA-256, e uma versão nova só entra três dias depois de publicada, a não ser que a atual pare de funcionar.
- **Interface local.** Só aceita conexões do próprio computador, num endereço sorteado a cada início, com sessão, conferência de origem e uma política de conteúdo que impede scripts de fora.
- **Opções do yt-dlp.** O campo de opções avançadas aceita uma lista fechada, sem as que executam comandos.

## Limites conhecidos

- A primeira instalação depende da confiança neste repositório e no site. O SHA-256 publicado ajuda a detectar um arquivo corrompido, mas fica no mesmo lugar que o arquivo.
- O executável não tem certificado comercial, e por isso o Windows mostra um aviso.
- Um programa malicioso que já rode com a sua conta do Windows tem o mesmo acesso que o Acervo.
- A opção "Usar login do navegador" dá ao yt-dlp acesso aos cookies do navegador. Ela vem desligada.
