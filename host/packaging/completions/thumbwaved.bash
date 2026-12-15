_thumbwaved() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    case "$prev" in
        -log-level)
            COMPREPLY=($(compgen -W "debug info warn error" -- "$cur"))
            return 0
            ;;
        -max-slots)
            COMPREPLY=($(compgen -W "1 2 3 4" -- "$cur"))
            return 0
            ;;
        -socket|-state-dir)
            COMPREPLY=($(compgen -f -- "$cur"))
            return 0
            ;;
    esac

    if [[ "$cur" == -* ]]; then
        COMPREPLY=($(compgen -W "-name -tcp -udp -dsu-addr -socket -state-dir -no-mdns -log-level -max-slots -version --version" -- "$cur"))
    fi
}

complete -F _thumbwaved thumbwaved
