[English](README.md) · **Português** · [Español](README.es.md)

# pmget v2 — Package Manager Getter

`pmget` é uma TUI e CLI nativa, rápida e navegável por mouse para explorar, instalar, remover e atualizar pacotes em **15 gerenciadores de pacotes** no Linux (incluindo Termux), macOS, BSD e Windows:

- **Sistema Linux, Termux e AUR**: `pkg` (Termux), `nala`, `apt`, `dnf`, `pacman`, `paru`, `yay`, `zypper`, `apk`
- **Universais**: `flatpak`, `snap`, `brew` (formulae + casks no macOS)
- **Windows**: `winget`, `choco`, `scoop` (além de `--wsl` para encaminhar ao WSL)

Escrito em Go com Bubble Tea e Lipgloss — binário nativo único com **zero dependências externas de TUI** (sem precisar de `fzf`, Bash 4+ ou Git Bash).

> Originalmente inspirado em [Hydra0xetc/Search](https://github.com/Hydra0xetc/Search).

## Instalação Rápida

### Linux / Termux / macOS / BSD
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash
```

Teve algum problema ou está migrando de uma instalação antiga? Use **`--fix`** para diagnosticar e corrigir automaticamente (instala dependências faltantes, remove binários antigos em conflito no PATH, ajusta `$PREFIX/bin`/`$PREFIX/tmp` no Termux e compila nativamente em Go se necessário):
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --fix
```

Outras opções do instalador:
```bash
# Instalar globalmente em /usr/local/bin (usa sudo)
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --usr

# Diretório customizado, versão específica ou compilação nativa a partir do código-fonte
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --dir ~/bin --version 2.0.0
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --from-source
```

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1 | iex
# Modo auto-reparo:
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1))) -Fix
```

### Compilar a partir do código-fonte (Go 1.24+)
```bash
git clone https://github.com/gabrielmsilva00/pmget.git
cd pmget
make install   # compila e instala em ~/.local/bin/pmget
```

### Atualização automática (`--self-upgrade`)
Depois de instalado, atualize direto para a release mais recente no GitHub (com verificação SHA-256):
```bash
pmget --self-upgrade
```

## Novidades da v2

- **Binário Nativo em Go (16 alvos)**: inicialização instantânea, zero dependência de `fzf`/Bash/Git Bash, binários estáticos prontos para Linux (`amd64`/`arm64`/`arm`/`386`/`riscv64`), Android/Termux (`android/arm64`, exigido pelo seccomp do Android), macOS (`amd64`/`arm64`), Windows (`amd64`/`arm64`/`386`), FreeBSD, OpenBSD e NetBSD — com fallback automático para compilação nativa no `install.sh`.
- **TUI Search-First, Mouse Completo e Responsiva para Mobile**: sempre pronta para digitar e filtrar ao vivo sem disparos acidentais por tecla única — barra de busca dedicada, cabeçalho/abas/rodapé adaptativos para telas estreitas (Termux/mobile), hover nas linhas, pills clicáveis (`All`/`Installed`/`Upgrades`/`Pending`, `↑All`, `Sudo`, `Update`, `Info`, `Apply`, `?`), clique no badge ou duplo clique para marcar ações, botão direito para copiar, scroll do mouse e modais clicáveis.
- **Troca Rápida de Package Manager**: detecta todos os gerenciadores suportados na máquina e permite alternar ao vivo na TUI (`Ctrl+P` ou clique em `[▾ pm]`), preservando seleções pendentes por gerenciador.
- **Preview Dividido Responsivo**: painel lateral de metadados em terminais largos (`>= 112` colunas) ou divisão superior/inferior em telas menores, com carregamento assíncrono com debounce e cache na sessão.
- **Painel de Jobs Integrado e Visualizador de Logs**: execute instalações, remoções, atualizações, update de cache e autoremove sem sair do `pmget`. Acompanhe o spinner e a última linha ao vivo, clique no job para abrir o log completo com scroll, clique com o botão direito para interromper/dispensar e tenha recarga automática do inventário ao concluir.
- **Elevação de Privilégios Zero-Senha**: o `pmget` **nunca lê nem armazena sua senha de sudo na memória**. No Linux, a elevação resolve automaticamente nesta ordem: ticket `sudo` ativo no SO (`sudo -n`) → `SUDO_ASKPASS` (`sudo -A -v`) → diálogo nativo do sistema via Polkit (`pkexec`, agrupando múltiplos comandos do mesmo job em um único prompt sem sair da TUI) → `sudo -v` nativo no `/dev/tty`. Alterne `auto`/`pkexec`/`sudo` pela tecla `A` no modal de confirmação.
- **Preferências Persistentes**: lembra automaticamente o package manager escolhido, estado de `Sudo`, visibilidade do painel `Info`, aba de filtro e modo de autenticação entre sessões.
- **5 Novos Backends**: `flatpak`, `snap` (com busca remota na loja via `Ctrl+S`), `scoop`, `paru` e `yay` (com busca remota no AUR via `Ctrl+S`).
- **Backup/Restauração e Manutenção**: `--export`, `--import <arquivo>`, `--autoremove` e `--list-pms`.

## Uso

### Modo TUI (Interativo)
```bash
pmget                  # Abre com o gerenciador salvo ou detectado automaticamente
pmget --pm flatpak     # Abre direto com Flatpak (override pontual)
pmget --show u         # Inicia na aba de atualizações disponíveis
pmget --refresh        # Ignora os caches de catálogo e atualizações
pmget --wsl --pm apt   # No Windows, executa dentro da distro WSL padrão
```

#### Atalhos de Teclado e Mouse (Modo Search-First)
| Entrada | Ação |
| --- | --- |
| Digitar direto | Busca fuzzy ranqueada ao vivo (`Backspace` / `Ctrl+W` / `Ctrl+K` edita/limpa) |
| `Ctrl+S` | Busca remota na loja (`snap`, `paru`, `yay`) |
| `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`, Scroll | Navegar na lista (`Ctrl+T` / `Ctrl+B` topo/fim) |
| `Alt+1` / `2` / `3` / `4` / Clique na aba | Alternar abas: All / Installed / Upgrades / Pending |
| `Space` / `←` / `→` / Clique no badge / Duplo clique | Marcar ou alternar ação (`[+]` Instalar / `[↑]` Atualizar / `[-]` Remover) |
| `Enter` / Clique em `[Apply]` | Modal de confirmação (`Enter` Painel de Jobs, `F` TTY em primeiro plano, `A` Modo de auth) |
| `Ctrl+U` / `Alt+U` / Clique em `[↑All]` | Selecionar todas as atualizações disponíveis |
| `Alt+M` / Clique em `[↻ Update]` | Atualizar metadados/cache do gerenciador |
| `Ctrl+R` / `Alt+R` | Recarregar listas de pacotes (ignorando cache) |
| `Alt+A` | Executar autoremove / limpeza (quando suportado) |
| `Ctrl+X` | Limpar todas as seleções pendentes |
| `Tab` / Clique em `[Sudo]` | Alternar elevação de privilégios (gerenciadores Linux) |
| `Ctrl+P` / Clique em `[▾ pm]` | Trocar gerenciador de pacotes detectado |
| `Ctrl+V` / Clique em `[Info]` | Alternar preview de informações (`Alt+[`/`]` ou Scroll para rolar) |
| `Ctrl+Y` / Botão direito | Copiar nome do pacote para a área de transferência |
| `Alt+Y` / `Alt+Clique` | Copiar comando CLI de instalação/atualização/remoção |
| `Ctrl+E` | Copiar lista de pacotes instalados para a área de transferência |
| Clique no Job / `Ctrl+L` | Abrir log completo do job com rolagem |
| Botão direito no Job | Parar job em execução / dispensar job concluído |
| `F1` / `Alt+?` / Clique em `[?]` | Abrir tela de ajuda completa |
| `Esc` / `Ctrl+C` | Limpar busca; `Esc` novamente com busca vazia para sair |

> Dica: os ícones de atalho no rodapé (`󱁐/󰍽²`) ficam nítidos com qualquer [Nerd Font](https://www.nerdfonts.com/) (ex.: JetBrainsMono Nerd Font).

### Modo CLI (Scripts)
```bash
pmget --list-pms
pmget -c -s -i vim ripgrep
pmget -c -s -r nano
pmget --pm winget -c --upgrade Git.Git
pmget --pm brew -c -i formula:wget
pmget -c -s --autoremove
pmget --info curl
pmget --export > packages.txt
pmget -c -s --import packages.txt
pmget --self-upgrade
```

## Cache e Preferências

- **Cache**: catálogos ficam salvos atomicamente em `${PMGET_CACHE_DIR:-${XDG_CACHE_HOME:-~/.cache}/pmget}/<pm>` por **1 hora**; checagens de atualização ficam em cache por **60 segundos** indexadas pelo hash SHA-256 do inventário instalado, invalidando automaticamente após qualquer instalação, remoção ou upgrade. Consultas com falha nunca sobrescrevem um cache válido.
- **Preferências**: salvas automaticamente em `${PMGET_CONFIG_DIR:-${XDG_CONFIG_HOME:-~/.config}/pmget}/config.json` (gerenciador de pacotes, sudo, painel Info, aba de filtro e modo de autenticação). Flags explícitas (`--pm`, `--show`, `-s`) e `PMGET_PM` prevalecem naquela execução sem sobrescrever seu gerenciador padrão salvo.

## Desenvolvimento

```bash
go vet ./...
go test -race ./...
make cross    # Compilação cruzada para todos os 16 alvos estáticos (Linux, Android/Termux, macOS, Windows, BSD)
make install  # Compila e instala em ~/.local/bin/pmget
```

## Licença

Apache-2.0
