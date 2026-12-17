[English](README.md) · [Português](README.pt-BR.md) · **Español**

# pmget v2 — Package Manager Getter

`pmget` es una TUI y CLI nativa, rápida y navegable con ratón para explorar, instalar, eliminar y actualizar paquetes en **15 gestores de paquetes** en Linux (incluido Termux), macOS, BSD y Windows:

- **Sistema Linux, Termux y AUR**: `pkg` (Termux), `nala`, `apt`, `dnf`, `pacman`, `paru`, `yay`, `zypper`, `apk`
- **Universales**: `flatpak`, `snap`, `brew` (formulae + casks en macOS)
- **Windows**: `winget`, `choco`, `scoop` (además de `--wsl` para ejecutar dentro de WSL)

Construido en Go con Bubble Tea y Lipgloss — un único binario nativo con **cero dependencias externas de TUI** (sin necesidad de `fzf`, Bash 4+ ni Git Bash).

> Inspirado originalmente en [Hydra0xetc/Search](https://github.com/Hydra0xetc/Search).

## Instalación Rápida

### Linux / Termux / macOS / BSD
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash
```

¿Problemas con la instalación? Usa **`--fix`** para diagnosticar y reparar automáticamente (instala requisitos faltantes, limpia binarios en conflicto en el PATH, corrige `$PREFIX/bin`/`$PREFIX/tmp` en Termux y compila nativamente en Go si es necesario):
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --fix
```

Otras opciones del instalador:
```bash
# Instalar globalmente en /usr/local/bin (usa sudo)
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --usr

# Directorio personalizado, versión específica o compilación nativa
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --dir ~/bin --version 2.0.0
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --from-source
```

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1 | iex
# Modo autorreparación:
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1))) -Fix
```

### Compilar desde el código fuente (Go 1.24+)
```bash
git clone https://github.com/gabrielmsilva00/pmget.git
cd pmget
make install   # compila e instala en ~/.local/bin/pmget
```

### Autoactualización (`--self-upgrade`)
Una vez instalado, actualiza directamente a la última release de GitHub (con verificación SHA-256):
```bash
pmget --self-upgrade
```

## Novedades de la v2

- **Binario Nativo en Go (16 destinos)**: inicio instantáneo, sin dependencias de `fzf`/Bash/Git Bash, binarios estáticos listos para Linux (`amd64`/`arm64`/`arm`/`386`/`riscv64`), Android/Termux (`android/arm64`, requerido por seccomp en Android), macOS (`amd64`/`arm64`), Windows (`amd64`/`arm64`/`386`), FreeBSD, OpenBSD y NetBSD — con compilación nativa automática de respaldo en `install.sh`.
- **TUI Search-First, Ratón Completo y Adaptada a Móvil**: siempre lista para escribir y filtrar en vivo sin disparos accidentales por tecla suelta — barra de búsqueda dedicada, cabecera/pestañas/pie adaptativos para pantallas estrechas (Termux/móvil), resaltado al pasar el cursor, botones clicables (`All`/`Installed`/`Upgrades`/`Pending`, `↑All`, `Sudo`, `Update`, `Info`, `Apply`, `?`), clic en la insignia o doble clic para marcar acciones, clic derecho para copiar, rueda del ratón y modales clicables.
- **Cambio Rápido de Gestor de Paquetes**: detecta todos los gestores compatibles instalados y permite cambiar en vivo dentro de la TUI (`Ctrl+P` o clic en `[▾ pm]`), conservando selecciones pendientes por gestor.
- **Vista Previa Dividida Adaptativa**: panel lateral de metadatos en terminales anchas (`>= 112` columnas) o división superior/inferior en pantallas estrechas, con carga asíncrona con debounce y caché por sesión.
- **Panel de Tareas Integrado y Visor de Logs**: ejecuta instalaciones, desinstalaciones, actualizaciones, refresco de metadatos y autoremove sin salir de `pmget`. Observa el spinner y la última línea en vivo, haz clic en cualquier tarea para ver el registro completo con desplazamiento, clic derecho para detener/descartar y recarga automática del inventario al finalizar.
- **Elevación de Privilegios Sin Contraseñas**: `pmget` **nunca lee ni retiene tu contraseña de sudo en memoria**. En Linux, la elevación se resuelve automáticamente en este orden: ticket `sudo` activo en el SO (`sudo -n`) → `SUDO_ASKPASS` (`sudo -A -v`) → diálogo nativo del sistema vía Polkit (`pkexec`, agrupando múltiples comandos de una tarea en un solo aviso sin salir de la TUI) → `sudo -v` nativo en `/dev/tty`. Alterna entre `auto`/`pkexec`/`sudo` con `A` en el modal de confirmación.
- **Preferencias Persistentes**: recuerda automáticamente tu gestor de paquetes, estado de `Sudo`, panel `Info`, pestaña de filtro y modo de autenticación entre sesiones.
- **5 Nuevos Backends**: `flatpak`, `snap` (con búsqueda remota en la tienda vía `Ctrl+S`), `scoop`, `paru` y `yay` (con búsqueda remota en AUR vía `Ctrl+S`).
- **Respaldo/Restauración y Mantenimiento**: `--export`, `--import <archivo>`, `--autoremove` y `--list-pms`.

## Uso

### Modo TUI (Interactivo)
```bash
pmget                  # Inicia con el gestor guardado o detectado automáticamente
pmget --pm flatpak     # Inicia directamente con Flatpak (uso puntual)
pmget --show u         # Abre en la pestaña de actualizaciones disponibles
pmget --refresh        # Ignora las cachés de catálogo y actualizaciones
pmget --wsl --pm apt   # Desde Windows, ejecuta dentro de la distro WSL predeterminada
```

#### Controles de Teclado y Ratón (Modo Search-First)
| Entrada | Acción |
| --- | --- |
| Escribir directo | Búsqueda difusa ordenada en vivo (`Backspace` / `Ctrl+W` / `Ctrl+K` edita/limpia) |
| `Ctrl+S` | Búsqueda remota en tienda (`snap`, `paru`, `yay`) |
| `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`, Rueda | Navegar por la lista (`Ctrl+T` / `Ctrl+B` inicio/final) |
| `Alt+1` / `2` / `3` / `4` / Clic en pestaña | Cambiar pestañas: All / Installed / Upgrades / Pending |
| `Space` / `←` / `→` / Clic en insignia / Doble clic | Marcar o alternar acción (`[+]` Instalar / `[↑]` Actualizar / `[-]` Eliminar) |
| `Enter` / Clic en `[Apply]` | Modal de confirmación (`Enter` Panel de Tareas, `F` TTY en primer plano, `A` Modo auth) |
| `Ctrl+U` / `Alt+U` / Clic en `[↑All]` | Seleccionar todas las actualizaciones disponibles |
| `Alt+M` / Clic en `[↻ Update]` | Actualizar caché de metadatos del gestor |
| `Ctrl+R` / `Alt+R` | Recargar listas de paquetes (sin caché) |
| `Alt+A` | Ejecutar autoremove / limpieza (cuando está disponible) |
| `Ctrl+X` | Limpiar todas las selecciones pendientes |
| `Tab` / Clic en `[Sudo]` | Alternar elevación de privilegios (gestores de Linux) |
| `Ctrl+P` / Clic en `[▾ pm]` | Cambiar de gestor de paquetes detectado |
| `Ctrl+V` / Clic en `[Info]` | Mostrar/ocultar vista previa (`Alt+[`/`]` o Rueda para desplazar) |
| `Ctrl+Y` / Clic derecho | Copiar nombre del paquete al portapapeles |
| `Alt+Y` / `Alt+Clic` | Copiar comando CLI de instalación/actualización/eliminación |
| `Ctrl+E` | Copiar lista de paquetes instalados al portapapeles |
| Clic en Tarea / `Ctrl+L` | Abrir visor completo del registro con desplazamiento |
| Clic derecho en Tarea | Detener tarea en ejecución / descartar tarea finalizada |
| `F1` / `Alt+?` / Clic en `[?]` | Mostrar ventana de ayuda completa |
| `Esc` / `Ctrl+C` | Limpiar búsqueda; pulsa `Esc` de nuevo con búsqueda vacía para salir |

> Consejo: los iconos de atajos del pie (`󱁐/󰍽²`) se renderizan con nitidez usando cualquier [Nerd Font](https://www.nerdfonts.com/) (p. ej., JetBrainsMono Nerd Font).

### Modo CLI (Scripting)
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

## Caché y Preferencias

- **Caché**: los catálogos se almacenan de forma atómica en `${PMGET_CACHE_DIR:-${XDG_CACHE_HOME:-~/.cache}/pmget}/<pm>` durante **1 hora**; las comprobaciones de actualizaciones se guardan durante **60 segundos** indexadas por el hash SHA-256 de tu inventario instalado, invalidándose automáticamente tras cualquier instalación, eliminación o actualización. Las consultas fallidas nunca sobrescriben una caché válida.
- **Preferencias**: se guardan automáticamente en `${PMGET_CONFIG_DIR:-${XDG_CONFIG_HOME:-~/.config}/pmget}/config.json` (gestor de paquetes, sudo, visibilidad del panel Info, pestaña de filtro y modo de autenticación). Las banderas explícitas (`--pm`, `--show`, `-s`) y `PMGET_PM` prevalecen en esa ejecución sin sobrescribir tu gestor predeterminado guardado.

## Desarrollo

```bash
go vet ./...
go test -race ./...
make cross    # Compilación cruzada para los 16 destinos estáticos (Linux, Android/Termux, macOS, Windows, BSD)
make install  # Compila e instala en ~/.local/bin/pmget
```

## Licencia

Apache-2.0
