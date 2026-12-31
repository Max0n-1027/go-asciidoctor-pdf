# frozen_string_literal: true

# Text::Hyphen のハイフネーションパターンを、Go 版 (internal/hyphen) が読み込むデータに書き出します。
#
#   gem install text-hyphen -v 1.6.0
#   ruby scripts/hyphen/export.rb internal/hyphen/data
#
# パターンのライセンスは言語ごとに異なり、元のファイルの先頭のコメントに書かれています。
# コメントはそのまま書き出し、再配布の条件が MIT License と両立しない言語や、条件が分からない言語は含めません。

require 'fileutils'
require 'zlib'
require 'text/hyphen'
require 'text/hyphen/language'

# 書き出さない言語
EXCLUDED = {
  'ga' => 'GPL', 'hu2' => 'GPL', 'id' => 'GPL', 'ms' => 'GPL', 'sk' => 'GPL',
  'pt' => '非商用に限る', 'hsb' => '非商用に限る',
  'cs' => '記載なし', 'mn' => '記載なし', 'no1' => '記載なし', 'no2' => '記載なし',
}.freeze

# Text::Hyphen のコメントに現在の条件が書かれていない言語の、作者が示しているライセンス。
# どれも tex-hyphen (https://github.com/hyphenation/tex-hyphen) が配布する hyph-*.tex とパターンが一致することを確かめてある。
PERMISSION = <<~'END'
  Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated
  documentation files (the "Software"), to deal in the Software without restriction, including without limitation
  the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and
  to permit persons to whom the Software is furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all copies or substantial portions of
  the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO
  THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF
  CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
  IN THE SOFTWARE.
END
LICENSES = {
  'en_us' => <<~'END',
    The patterns and exceptions are those of hyph-en-us.tex (ushyphmax.tex), version 2005-05-30:
    Copyright (C) 1990, 2004, 2005 Gerard D.C. Kuiken
    Copying and distribution of this file, with or without modification, are permitted in any medium without
    royalty provided the copyright notice and this notice are preserved.
    This notice supersedes the terms of 1990 quoted below.
  END
  'ia' => <<~'END',
    The patterns are those of hyph-ia.tex (iahyphen.tex), version 0.2c 2005-06-28:
    Copyright (C) 1989-2005 Peter Kleiweg
    This work may be distributed and/or modified under the conditions of the LaTeX Project Public License,
    version 1.3 (https://latex-project.org/lppl/). The file has been converted to another format.
  END
  'lt' => <<~END,
    The patterns are those of hyph-lt.tex:
    Copyright (C) 1992 Sigitas Tolušis, Yannis Haralambous
    #{PERMISSION}
  END
}.transform_values {|text| text.lines.map {|line| "# #{line}".strip } << '#' }.freeze

# 他の言語のパターンを使う名前
ALIASES = { 'de' => 'de1', 'hu' => 'hu1' }.freeze

# 内容が同じなら同じファイルになるように、更新日時を固定した ZIP ファイルを作る
def write_zip path, entries
  directory = ''.b
  body = entries.each_with_object ''.b do |(name, text), out|
    data = (Zlib::Deflate.new 9, -Zlib::MAX_WBITS).deflate text.b, Zlib::FINISH
    # 版、フラグ (名前は UTF-8)、圧縮方式、時刻、日付 (1980-01-01)、CRC、圧縮後と圧縮前の大きさ、名前の長さ、拡張領域の長さ
    header = [20, 0x800, 8, 0, 0x21, (Zlib.crc32 text), data.bytesize, text.bytesize, name.bytesize, 0].pack 'vvvvvVVVvv'
    directory << "PK\x01\x02".b << [20].pack('v') << header << [0, 0, 0, 0, out.bytesize].pack('vvvVV') << name
    out << "PK\x03\x04".b << header << name << data
  end
  File.binwrite path, body + directory + "PK\x05\x06".b + ([0, 0, entries.size, entries.size, directory.bytesize, body.bytesize, 0].pack 'vvvvVVv')
end

out = ARGV[0]
FileUtils.mkdir_p out
source = File.join (Gem.loaded_specs['text-hyphen'] || (Gem::Specification.find_by_name 'text-hyphen')).gem_dir, 'lib/text/hyphen/language'
names = Dir[File.join source, '*.rb'].map {|it| File.basename it, '.rb' }.sort
entries = (names - EXCLUDED.keys - ALIASES.keys).each_with_object({}) do |name, accum|
  begin
    language = (Text::Hyphen.new language: name).language
  rescue NameError, ArgumentError => e
    # Text::Hyphen 側の誤りで、読み込めない言語や、パターンは読み込めても別名を付けられない言語がある
    warn "#{name}: #{e.message.lines.first}"
    next unless Text::Hyphen::Language.const_defined? name.upcase
    language = Text::Hyphen::Language.const_get name.upcase
  end
  # 空行やコード以外が始まるまでがライセンスなどのコメント
  comment = (File.readlines File.join(source, '1.9', "#{name}.rb"), encoding: 'UTF-8').take_while {|line| line.start_with? '#' or line.strip.empty? }
  comment = comment.map(&:strip).reject {|line| line.empty? || (line.include? '-*-') }
  comment = LICENSES[name] + comment if LICENSES.key? name
  # % で始まるコメントを取り除くのはパターンだけで、例外の一覧ではコメントの中の単語も例外になる
  patterns = (language.instance_variable_get :@pattern_text).lines.map {|line| (line.sub %r/%.*/, '').split.join ' ' }.reject(&:empty?)
  exceptions = (language.instance_variable_get :@exception_text).lines.map {|line| line.split.join ' ' }.reject(&:empty?)
  accum["#{name}.txt"] = <<~END
    #{comment.join ?\n}
    left #{language.left}
    right #{language.right}
    patterns
    #{patterns.join ?\n}
    exceptions
    #{exceptions.join ?\n}
  END
end
write_zip File.join(out, 'patterns.zip'), entries
