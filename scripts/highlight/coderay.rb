# frozen_string_literal: true

# CodeRay の字句解析器を、Go 版 (internal/highlight/coderay) が読み込むデータに書き出します。
#
#   gem install coderay -v 1.1.3
#   ruby scripts/highlight/coderay.rb internal/highlight/coderay/data
#
# 字句解析器はメソッドで書かれています。メソッドを構文木に変換し (ast.rb)、Go 版がそれを実行します。

require 'coderay'
require 'fileutils'
require 'zlib'
require_relative 'ast'

class CodeRayExporter < SyntaxTreeExporter
  def classes
    @classes ||= (CodeRay::Scanners.list - %i(scanner)).map {|id| CodeRay::Scanners[id] }.uniq.sort_by {|klass| short_name klass }
  end

  def aliases
    classes
    CodeRay::Scanners.plugin_hash.to_a.filter_map do |name, target|
      target = CodeRay::Scanners[target] if String === target
      [name, (short_name target)] if name != :default && name != (short_name target)
    end.sort.to_h
  end

  # 継承したメソッドも、クラスごとに変換する (self.class の定数がクラスによって異なるため)。
  # 同じ名前のメソッドは子から親の順に並べ、super で次のものを呼び出す。
  def scanner klass
    start_pool
    methods = klass.ancestors.take_while {|it| it != CodeRay::Scanners::Scanner }.each_with_object({}) do |mod, accum|
      next unless Class === mod
      (mod.instance_methods(false) + mod.private_instance_methods(false)).sort.each do |name|
        (accum[name] ||= []) << (method_body klass, (mod.instance_method name))
      end
    end
    { methods: methods, options: (literal klass::DEFAULT_OPTIONS), pool: @pool }
  end

  private

  def lexer?(value) = Class === value && value < CodeRay::Scanners::Scanner

  def short_name(klass) = klass.plugin_id.to_s

  def scopes = [CodeRay, CodeRay::Scanners]

  # 文字列はいつも UTF-8 なので、文字コードを調べる処理は結果に置き換える
  def encode_call node, context
    case node.name
    when :respond_to? then true
    when :name then ['s', 'UTF-8']
    else super
    end
  end

  # 4 番目の要素は、大文字と小文字を区別しないことを示す
  def hash_literal value
    data = super
    data[4] = true if value.class.name.end_with? 'CaseIgnoring'
    data
  end
end

if $PROGRAM_NAME == __FILE__
  out = ARGV[0]
  exporter = CodeRayExporter.new
  FileUtils.mkdir_p out
  data = {
    version: CodeRay::VERSION,
    aliases: exporter.aliases,
    file_types: { extensions: CodeRay::FileType::TypeFromExt, names: CodeRay::FileType::TypeFromName },
    scanners: exporter.classes.to_h {|klass| [klass.plugin_id, (exporter.scanner klass)] },
  }
  File.binwrite File.join(out, 'scanners.json.z'), (Zlib.deflate (JSON.generate data), 9)
end
