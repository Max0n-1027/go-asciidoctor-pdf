# frozen_string_literal: true

# Rouge の字句解析器とテーマを、Go 版 (internal/highlight/rouge) が読み込むデータに書き出します。
#
#   gem install rouge -v 4.7.0
#   ruby scripts/highlight/rouge.rb internal/highlight/rouge/data path/to/asciidoctor-pdf
#
# 2 番目の引数は Asciidoctor PDF のソースコードの場所で、既定のテーマ (asciidoctor_pdf_default) を読み込むために使います。
#
# 字句解析器の規則には Ruby のブロックが含まれます。ブロックとメソッドは構文木に変換し (ast.rb)、Go 版がそれを実行します。

require 'fileutils'
require 'rouge'
require 'zlib'
require_relative 'ast'

# 規則の引数を記録する (Rouge は引数をすべて Proc に変えてしまうため)
Rouge::RegexLexer::StateDSL.prepend(Module.new do
  def rule re, tok = nil, next_state = nil, &callback
    super
    rules.last.instance_variable_set :@definition, [tok, next_state, callback]
  end
end)

class RougeExporter < SyntaxTreeExporter
  # Go で実装する字句解析器 (規則を持たない)
  NATIVE = [Rouge::Lexer, Rouge::RegexLexer, Rouge::Lexers::PlainText, Rouge::Lexers::Escape, Rouge::Lexers::ConsoleLexer, Rouge::Lexers::IRBLexer].freeze

  def initialize
    super
    @class_calls[:detect?] = true
  end

  def classes
    @classes ||= ObjectSpace.each_object(Class).select {|c| c < Rouge::Lexer }.sort_by(&:name)
  end

  def short_name klass
    klass.name.sub(/\ARouge::(?:Lexers::)?/, '')
  end

  def registry
    Rouge::Lexer.send(:registry).to_h {|name, klass| [name, (short_name klass)] }.sort.to_h
  end

  def mimetypes
    owners = Rouge::Lexer.all.flat_map {|klass| klass.mimetypes.map {|type| [type, (short_name klass)] } }.group_by(&:first)
    owners.filter_map {|type, pairs| [type, pairs[0][1]] if pairs.uniq.size == 1 }.sort.to_h
  end

  def detectable
    Rouge::Lexer.all.select {|klass| klass.singleton_methods(false).include? :detect? }.map {|klass| short_name klass }.sort
  end

  def lexer klass
    start_pool
    data = { name: (short_name klass), tag: klass.tag, parent: (short_name klass.superclass) }
    unless NATIVE.include? klass
      data[:states] = klass.state_definitions.own_keys.to_h {|name| [name, (state klass, klass.state_definitions[name])] }
      data[:start] = own_start_procs(klass).map {|callback| proc_body klass, callback, :start }
      data[:methods] = methods klass
      data[:class_methods] = class_methods klass
    end
    data
  end

  # 他の字句解析器のブロックから呼ばれるクラスメソッドの戻り値は、すべての規則を変換し終えてから求める
  def finish klass, data
    return if NATIVE.include? klass
    values = @class_calls.keys.sort.each_with_object({}) do |name, accum|
      next unless (klass.respond_to? name) && (klass.method name).source_location&.first&.include?('/lexers/')
      next unless [0, -1].include?((klass.method name).arity)
      next if klass.superclass.respond_to?(name) && klass.superclass.method(name).owner == klass.method(name).owner && klass.superclass.send(name).equal?(klass.send(name))
      accum[name] = klass.send name
    end
    # 値を求める途中で他の値を書き換えるクラスがあるため、すべて求め終えてから変換する
    data[:values] = values.transform_values {|value| literal value }
    data[:pool] = @pool
  end

  private

  def lexer?(value) = Class === value && value <= Rouge::Lexer

  def scopes = [Rouge::Lexers, Rouge]

  def own_start_procs klass
    klass.start_procs.first(klass.start_procs.count - klass.superclass.start_procs.count).then do |own|
      # InheritableList は親の要素を先に並べる
      all = klass.start_procs.to_a
      own.empty? ? [] : all.last(own.size)
    end
  rescue NoMethodError
    []
  end

  def state klass, dsl
    dsl.send :load!
    dsl.rules.map do |rule|
      next rule if ::String === rule
      token, next_state, callback = rule.instance_variable_get :@definition
      entry = [rule.re.source, rule.re.options & 7]
      if callback
        entry << { do: (proc_body klass, callback, :rule) }
      else
        entry << token.qualname
        entry << (next_state.is_a?(Array) ? next_state : [next_state]) if next_state
      end
      entry
    end
  rescue StandardError => e
    # Rouge 側の誤りで使えない状態がある。入ったときの失敗も再現する
    warn "#{klass.name} :#{dsl.name}: #{e.class}: #{e.message.lines.first.chomp}"
    nil
  end

  # name は、ブロックを受け取ったメソッド (rule または start) の名前
  def proc_body klass, callback, name
    file, line = callback.source_location
    # 引数が複数の行にわたるとき、Ruby が返す行番号はブロックの開始行とは限らない
    calls = find(parse file) {|n| Prism::CallNode === n && n.name == name && Prism::BlockNode === n.block && ((lines n)[0]..(lines n.block)[0]).cover?(line) }
    block = calls.max_by {|n| (lines n)[0] }&.block
    block ||= find(parse file) {|n| Prism::LambdaNode === n && (lines n)[0] == line }.last
    raise Unsupported, "no block at #{file}:#{line}" unless block
    # instance_eval の中で binding を使うと、String などの字句の種類が Ruby の同名の定数と取り違えられる
    context = Context.new ->(source) { (source.match? /\A[A-Z][\w:]*\z/) ? (evaluate_in klass, source) : (callback.binding.eval source) }
    params = parameter_names block
    params.each {|it| context.bind it }
    [params, (encode block.body, context)]
  end

  # 字句解析器のクラスと、そこに取り込まれたモジュールのメソッド
  def methods klass
    modules = klass.ancestors.take_while {|it| it != klass.superclass }
    modules.reverse.each_with_object({}) do |mod, accum|
      (mod.instance_methods(false) + mod.private_instance_methods(false)).sort.each {|name| accum[name] = method_body klass, (mod.instance_method name) }
    end.compact
  end

  def class_methods klass
    @class_calls.keys.sort.each_with_object({}) do |name, accum|
      next unless klass.singleton_methods(false).include? name
      method = klass.method name
      accum[name] = method_body klass, method if method.arity > 0
    end
  end
end

def themes
  Rouge::Theme.registry.sort.to_h do |name, theme|
    styles = theme.styles.keys.to_h do |token|
      style = theme.get_own_style token
      attrs = %i(fg bg).filter_map {|key| (color = style.send key) && [key, (color.delete '#')] }.to_h
      style.each {|key, value| attrs[key] = value unless %i(fg bg).include? key }
      [token.qualname, attrs]
    end
    [name, styles]
  end
end

if $PROGRAM_NAME == __FILE__
  out, asciidoctor_pdf = ARGV
  require File.join asciidoctor_pdf, 'lib/asciidoctor/pdf/ext/rouge/themes/asciidoctor_pdf_default'
  exporter = RougeExporter.new
  exporter.classes.each {|klass| exporter.lexer klass }
  # 呼び出されるクラスメソッドがすべて分かったので、もう一度変換して値を集める
  offsets = {}
  bin = exporter.classes.map do |klass|
    data = exporter.lexer klass
    exporter.finish klass, data
    Zlib.deflate (JSON.generate data), 9
  end
  exporter.classes.zip(bin).inject 0 do |offset, (klass, chunk)|
    offsets[exporter.short_name klass] = [offset, chunk.bytesize]
    offset + chunk.bytesize
  end
  FileUtils.mkdir_p out
  File.binwrite File.join(out, 'lexers.bin'), bin.join
  File.write File.join(out, 'index.json'), "#{JSON.pretty_generate version: Rouge.version, registry: exporter.registry, lexers: offsets, mimetypes: exporter.mimetypes, detectable: exporter.detectable}\n"
  File.write File.join(out, 'themes.json'), "#{JSON.pretty_generate themes}\n"
end
