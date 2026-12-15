_thumbwavectl() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    case "$prev" in
        -socket)
            COMPREPLY=($(compgen -f -- "$cur"))
            return 0
            ;;
        revoke)
            COMPREPLY=($(compgen -W "$(thumbwavectl __complete devices 2>/dev/null)" -- "$cur"))
            return 0
            ;;
        completion)
            COMPREPLY=($(compgen -W "bash zsh" -- "$cur"))
            return 0
            ;;
        -mode)
            COMPREPLY=($(compgen -W "generic generic_dsu dualsense" -- "$cur"))
            return 0
            ;;
        -activation)
            COMPREPLY=($(compgen -W "always_on hold_lt off" -- "$cur"))
            return 0
            ;;
        --slot|-slot)
            COMPREPLY=($(compgen -W "1 2 3 4" -- "$cur"))
            return 0
            ;;
    esac

    local subcmd=""
    local sub2=""
    local i
    for ((i = 1; i < COMP_CWORD; i++)); do
        case "${COMP_WORDS[i]}" in
            -socket)
                ((i++))
                ;;
            -*)
                ;;
            *)
                if [[ -z "$subcmd" ]]; then
                    subcmd="${COMP_WORDS[i]}"
                elif [[ -z "$sub2" ]]; then
                    sub2="${COMP_WORDS[i]}"
                fi
                ;;
        esac
    done

    if [[ -z "$subcmd" ]]; then
        if [[ "$cur" == -* ]]; then
            COMPREPLY=($(compgen -W "-socket -version --version" -- "$cur"))
        else
            COMPREPLY=($(compgen -W "status pair devices revoke profile doctor completion" -- "$cur"))
        fi
        return 0
    fi

    if [[ "$subcmd" == "profile" ]]; then
        if [[ -z "$sub2" ]]; then
            COMPREPLY=($(compgen -W "list use create delete" -- "$cur"))
            return 0
        fi
        case "$sub2" in
            use)
                if [[ "$cur" == -* ]]; then
                    COMPREPLY=($(compgen -W "--slot -slot" -- "$cur"))
                else
                    COMPREPLY=($(compgen -W "$(thumbwavectl __complete profiles 2>/dev/null)" -- "$cur"))
                fi
                ;;
            delete)
                COMPREPLY=($(compgen -W "$(thumbwavectl __complete profiles 2>/dev/null)" -- "$cur"))
                ;;
            create)
                if [[ "$cur" == -* ]]; then
                    COMPREPLY=($(compgen -W "-id -name -mode -motion -hz -activation -sensitivity -deadzone" -- "$cur"))
                fi
                ;;
        esac
    fi
}

complete -F _thumbwavectl thumbwavectl
