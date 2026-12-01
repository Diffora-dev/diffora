# Template for Diffora-dev/homebrew-tap/Formula/diffora.rb.
# The release workflow fills in url and sha256 on every tag.
class Diffora < Formula
  desc "Draws a repo as a metro-style map and lights up what a PR changed"
  homepage "https://github.com/Diffora-dev/diffora"
  url "https://github.com/Diffora-dev/diffora/archive/refs/tags/v0.0.0.tar.gz"
  sha256 "0000000000000000000000000000000000000000000000000000000000000000"
  license :cannot_represent
  head "https://github.com/Diffora-dev/diffora.git", branch: "main"

  depends_on "go" => :build

  def install
    # tree-sitter needs cgo, so build from source on the user's machine.
    system "go", "build", *std_go_args(ldflags: "-s -w"), "./cmd/diffora"
  end

  test do
    # No arguments prints usage and exits 2.
    output = shell_output("#{bin}/diffora 2>&1", 2)
    assert_match "diffora init", output
  end
end
