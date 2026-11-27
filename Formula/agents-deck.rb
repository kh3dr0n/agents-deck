class AgentsDeck < Formula
  desc "Watch and answer your Claude Code and Codex agents from your phone"
  homepage "https://github.com/kh3dr0n/agents-deck"
  url "https://github.com/kh3dr0n/agents-deck/archive/refs/tags/v0.6.0.tar.gz"
  sha256 "63e60d980c60618a4521f1660dd93b056a08a6dc93fd8e083d4ed99352ea6365"
  head "https://github.com/kh3dr0n/agents-deck.git", branch: "main"

  depends_on "go" => :build
  depends_on "tmux"

  def install
    cd "backend" do
      ENV["CGO_ENABLED"] = "0"
      system "go", "build", "-trimpath", *std_go_args(ldflags: "-s -w -X main.version=#{version}", output: bin/"agentctl"),
             "./cmd/agentctl"
    end
  end

  service do
    # The deck keeps its data and log in ~/.local/share/agents-terminal, as agentctl does.
    run [opt_bin/"agentctl", "serve", "--log", "#{Dir.home}/.local/share/agents-terminal/agentd.log"]
    keep_alive true
    process_type :interactive
    # Agents start in your tools: Claude Code installs into ~/.local/bin.
    environment_variables PATH: "#{Dir.home}/.local/bin:#{std_service_path_env}"
    log_path var/"log/agents-deck.log"
    error_log_path var/"log/agents-deck.log"
  end

  def caveats
    <<~EOS
      Start the service now and at every login:
        brew services start agents-deck

      Then open the dashboard, and pair your phone (scan the QR code):
        agentctl web
        agentctl pair phone
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/agentctl version")
  end
end
