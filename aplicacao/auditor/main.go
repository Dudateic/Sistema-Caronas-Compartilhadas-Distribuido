package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"Sistema-Caronas-Compartilhadas-Distribuido/componentes/blockchain"
)

func main() {
	ledgerPath := flag.String("ledger", "dados/blockchain.json", "caminho para o arquivo blockchain.json")
	dirIDs := flag.String("identidades", "", "diretorio contendo chaves publicas (opcional para validar assinaturas Ed25519)")
	reserva := flag.String("reserva", "", "auditar historico completo de um itinerario/reserva")
	saldo := flag.String("saldo", "", "auditar saldo atual e extrato de uma conta")
	usuario := flag.String("usuario", "", "auditar saldo, reputacao portavel e historico de um usuario")
	saidaJSON := flag.Bool("json", false, "imprimir resultado em formato JSON")
	flag.Parse()

	auditor, err := blockchain.AbrirAuditorOffline(*ledgerPath, *dirIDs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[ERRO DE AUDITORIA] %v\n", err)
		os.Exit(1)
	}

	switch {
	case *reserva != "":
		rel := auditor.AuditarItinerario(*reserva)
		if *saidaJSON {
			imprimirJSON(rel)
			return
		}
		fmt.Printf("=== AUDITORIA DE ITINERARIO: %s ===\n", rel.ReservaID)
		if rel.Bloqueio != nil {
			fmt.Printf("Status: %s | Passageiro: %s | Valor: %d centavos | Devolvido: %d | Retido: %d\n",
				rel.Bloqueio.Status, rel.Bloqueio.Passageiro, rel.Bloqueio.ValorTotal,
				rel.Bloqueio.ValorDevolvido, rel.Bloqueio.ValorRetido)
		}
		imprimirEventos(rel.Eventos)

	case *saldo != "":
		rel := auditor.AuditarSaldo(*saldo)
		if *saidaJSON {
			imprimirJSON(rel)
			return
		}
		fmt.Printf("=== AUDITORIA DE SALDO: %s ===\n", rel.Conta)
		fmt.Printf("Saldo Atual: %d centavos (R$ %.2f) | Nonce: %d\n", rel.Saldo, float64(rel.Saldo)/100.0, rel.Nonce)
		imprimirEventos(rel.Extrato)

	case *usuario != "":
		rel := auditor.AuditarUsuario(*usuario)
		if *saidaJSON {
			imprimirJSON(rel)
			return
		}
		fmt.Printf("=== AUDITORIA DE USUARIO: %s ===\n", rel.Usuario)
		fmt.Printf("Saldo: %d centavos (R$ %.2f) | Nonce: %d\n", rel.Saldo, float64(rel.Saldo)/100.0, rel.Nonce)
		fmt.Printf("Reputacao: media=%.2f (%d avaliacoes) | ausencias=%d | cancelamentos_tardios=%d | denuncias=%d\n",
			rel.Reputacao.MediaNotas, rel.Reputacao.TotalAvaliacoes,
			rel.Reputacao.AusenciasEmbarque, rel.Reputacao.CancelamentosTardios, rel.Reputacao.Denuncias)
		imprimirEventos(rel.Eventos)

	default:
		resumo := auditor.Resumo()
		if *saidaJSON {
			imprimirJSON(resumo)
			return
		}
		fmt.Println("=== AUDITORIA INDEPENDENTE DO LEDGER (OK) ===")
		fmt.Printf("Blocos validos: %v\nHash da ponta:  %v\nContas ativas:  %v\nEscrows:        %v\nAssinaturas:    %v\n",
			resumo["total_blocos"], resumo["hash_ponta"], resumo["total_contas"], resumo["total_escrows"], resumo["assinaturas_ok"])
	}
}

func imprimirEventos(eventos []blockchain.EventoAuditado) {
	if len(eventos) == 0 {
		fmt.Println("Nenhum evento encontrado no ledger.")
		return
	}
	for _, ev := range eventos {
		fmt.Printf("  [Bloco #%d | %s] %s: %s -> %s | valor=%d | %s\n",
			ev.BlocoIndice, ev.Proponente, ev.Tipo, ev.Remetente, ev.Destinatario, ev.Valor, ev.Detalhes)
	}
}

func imprimirJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
