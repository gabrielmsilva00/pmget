[English](README.md) · [Português](README.pt-BR.md) · **Español**

# pmget v2 — Package Manager Getter

`pmget` es una TUI y CLI nativa, rápida y navegable con ratón para explorar, instalar, eliminar y actualizar paquetes en **14 gestores de paquetes** en Linux, macOS y Windows:

- **Sistema Linux y AUR**: `nala`, `apt`, `dnf`, `pacman`, `paru`, `yay`, `zypper`, `apk`
- **Universales**: `flatpak`, `snap`, `brew` (formulae + casks en macOS)
- **Windows**: `winget`, `choco`, `scoop` (además de `--wsl` para ejecutar dentro de WSL)

Construido en Go con Bubble Tea y Lipgloss — un único binario nativo con **cero dependencias externas de TUI** (sin necesidad de `fzf`, Bash 4+ ni Git Bash).

> Inspirado originalmente en [Hydra0xetc/Search](https://github.com/Hydra0xetc/Search).

## Instalación Rápida

### Linux / macOS
```bash
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash
```

Opciones del instalador:
```bash
# Instalar globalmente en /usr/local/bin (usa sudo)
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --usr

# Instalar en /root/.local/bin, directorio personalizado o versión específica
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --root
curl -fsSL https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.sh | bash -s -- --dir ~/bin --version 2.0.0
```

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/gabrielmsilva00/pmget/main/install.ps1 | iex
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

- **Binario Nativo en Go**: inicio instantáneo, sin dependencias de `fzf`/Bash/Git Bash, binarios listos para Linux, macOS y Windows (`amd64` y `arm64`).
- **TUI estilo Dracula con Ratón Completo**: resaltado al pasar el cursor, botones interactivos en la cabecera (`All`/`Installed`/`Upgrades`/`Pending`, `Sudo`, `Update`, `Info`, `Apply`), clic en la insignia o doble clic para marcar acciones, clic derecho para copiar, rueda del ratón en listas, vista previa, registros y modales, además de elementos y botones clicables en todos los modales.
- **Cambio Rápido de Gestor de Paquetes**: detecta todos los gestores compatibles instalados y permite cambiar en vivo dentro de la TUI (`m` o clic en `[▾ pm]`), conservando selecciones pendientes por gestor.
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

#### Controles de Teclado y Ratón
| Entrada | Acción |
| --- | --- |
| `/` | Enfocar búsqueda difusa ordenada (`Esc` sale, 2.º `Esc` limpia) |
| `Ctrl+S` | Búsqueda remota en tienda (`snap`, `paru`, `yay`) |
| `↑`/`↓`, `j`/`k`, Rueda | Navegar por la lista (`g`/`G`, `PgUp`/`PgDn`) |
| `1` / `2` / `3` / `4` | Cambiar pestañas: All / Installed / Upgrades / Pending |
| `Space` / `←` / `→` / Clic en insignia / Doble clic | Marcar o alternar acción (`[+]` Instalar / `[↑]` Actualizar / `[-]` Eliminar) |
| `Enter` / Clic en `[Apply]` | Modal de confirmación (`Enter` Panel de Tareas, `F` TTY en primer plano, `A` Modo auth) |
| `u` / `Ctrl+U` | Seleccionar todas las actualizaciones disponibles |
| `U` / Clic en `[↻ Update]` | Actualizar caché de metadatos del gestor |
| `r` / `Ctrl+R` | Recargar listas de paquetes (sin caché) |
| `a` | Ejecutar autoremove / limpieza (cuando está disponible) |
| `x` | Limpiar todas las selecciones pendientes |
| `Tab` / Clic en `[Sudo]` | Alternar elevación de privilegios (gestores de Linux) |
| `m` / `Ctrl+P` / Clic en `[▾ pm]` | Cambiar de gestor de paquetes detectado |
| `v` / `Ctrl+V` / Clic en `[Info]` | Mostrar/ocultar vista previa (`[`/`]` o Rueda para desplazar) |
| `y` / Clic derecho | Copiar nombre del paquete al portapapeles |
| `Y` / `Alt+Clic` | Copiar comando CLI de instalación/actualización/eliminación |
| `e` | Copiar lista de paquetes instalados al portapapeles |
| Clic en Tarea / `L` | Abrir visor completo del registro con desplazamiento |
| Clic derecho en Tarea | Detener tarea en ejecución / descartar tarea finalizada |
| `?` | Mostrar ventana de ayuda completa |
| `q` / `Esc` | Salir (pregunta si hay cambios pendientes) |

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
make cross    # Compilación cruzada para Linux, macOS y Windows (amd64 + arm64)
make install  # Compila e instala en ~/.local/bin/pmget
```

## Licencia

Apache-2.0
